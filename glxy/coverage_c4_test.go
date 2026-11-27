package glxy

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	toolv1 "glxymesh.com/sdk/internal/toolv1"
)

type transportC4 func(*http.Request) (*http.Response, error)

func (f transportC4) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type brokenBodyC4 struct{}

func (brokenBodyC4) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func (brokenBodyC4) Close() error             { return nil }
func responseC4(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Status: http.StatusText(code), Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestEgressFailurePathsC4(t *testing.T) {
	for _, tc := range []struct {
		name, url, body string
		broken          bool
		transport       transportC4
		want            string
	}{
		{name: "unconfigured", want: "no egress gateway"},
		{name: "body read", url: "http://egress", broken: true, want: "unexpected EOF"},
		{name: "large body", url: "http://egress", body: strings.Repeat("x", maxBodyBytes+1), want: "over 4 MB"},
		{name: "invalid protobuf string", url: "http://egress", body: "", want: "UTF-8", transport: nil},
		{name: "bad endpoint", url: ":bad", want: "missing protocol"},
		{name: "transport", url: "http://egress", want: "disconnected", transport: func(*http.Request) (*http.Response, error) { return nil, errors.New("disconnected") }},
		{name: "response read", url: "http://egress", want: "unexpected EOF", transport: func(*http.Request) (*http.Response, error) {
			r := responseC4(200, "")
			r.Body = brokenBodyC4{}
			return r, nil
		}},
		{name: "invalid protobuf", url: "http://egress", want: "invalid wire", transport: func(*http.Request) (*http.Response, error) { return responseC4(200, "\xff"), nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "https://example.test", strings.NewReader(tc.body))
			if tc.broken {
				req.Body = brokenBodyC4{}
			}
			if tc.name == "invalid protobuf string" {
				req.Header.Set("X-Invalid", string([]byte{255}))
			}
			tr := &egressTransport{url: tc.url, client: &http.Client{Transport: tc.transport}}
			if _, err := tr.RoundTrip(req); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %s", err, tc.want)
			}
		})
	}
}

func TestSecretValueC4(t *testing.T) {
	for _, tc := range []struct {
		name, url, body, want string
		code                  int
		broken                bool
	}{
		{name: "unconfigured", want: "no egress gateway"},
		{name: "invalid endpoint", url: ":bad", want: "missing protocol"},
		{name: "refused JSON", url: "http://egress", code: 403, body: `{"error":"not approved"}`, want: "not approved"},
		{name: "refused text", url: "http://egress", code: 403, body: " forbidden ", want: "forbidden"},
		{name: "refused empty", url: "http://egress", code: 403, want: "Forbidden"},
		{name: "read error", url: "http://egress", code: 200, broken: true, want: "unexpected EOF"},
		{name: "decode error", url: "http://egress", code: 200, body: "{", want: "unexpected EOF"},
		{name: "success", url: "http://egress", code: 200, body: `{"value":"test-value","future":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Ctx{Context: context.Background(), egressURL: tc.url, token: "grant", client: &http.Client{Transport: transportC4(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Authorization") != "Bearer grant" || r.URL.EscapedPath() != "/secret/a%2Fb" {
					t.Errorf("request = %s %v", r.URL, r.Header)
				}
				res := responseC4(tc.code, tc.body)
				if tc.broken {
					res.Body = brokenBodyC4{}
				}
				return res, nil
			})}}
			got, err := c.SecretValue("a/b")
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("error = %v", err)
				}
			} else if err != nil || got != "test-value" {
				t.Fatalf("value = %q, %v", got, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := &Ctx{Context: ctx, egressURL: "http://127.0.0.1:1", client: http.DefaultClient}
	if _, err := c.SecretValue("key"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled = %v", err)
	}
}

func TestToolAndResultFailuresC4(t *testing.T) {
	f := Func(func(c *Ctx, in map[string]any) (any, error) { c.Log().Warn("warning"); return in, nil })
	c := &Ctx{Context: context.Background(), log: &Logger{}}
	if c.Remaining() != 0 {
		t.Fatal("deadline without a context deadline")
	}
	for _, args := range []string{"", "null"} {
		if _, err := f.call(c, json.RawMessage(args)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.call(c, json.RawMessage("[")); err == nil || !strings.Contains(err.Error(), "arguments:") {
		t.Fatalf("arguments = %v", err)
	}
	f.defaults = map[string]json.RawMessage{"broken": json.RawMessage("[")}
	if _, err := f.call(c, nil); err == nil {
		t.Fatal("invalid defaults accepted")
	}
	t.Run("invalid generated defaults", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatal("invalid defaults accepted")
			}
		}()
		f.WithDefaults("{")
	})
	r := &router{tools: map[string]Tool{
		"invalid result": Func(func(*Ctx, struct{}) (any, error) { return make(chan int), nil }),
		"invalid string": Func(func(*Ctx, struct{}) (any, error) { return nil, Errorf("%s", string([]byte{255})) }),
	}}
	if got := result(t, r.handle(context.Background(), event("invalid result", "{}"))); got.ErrorKind != toolv1.ErrorKind_ERROR_KIND_CRASH || !strings.Contains(got.ErrorMessage, "isn't JSON") {
		t.Fatalf("result = %v", got)
	}
	if got := result(t, r.handle(context.Background(), event("invalid string", "{}"))); got.ErrorKind != toolv1.ErrorKind_ERROR_KIND_CRASH || !strings.Contains(got.ErrorMessage, "could not be encoded") {
		t.Fatalf("result = %v", got)
	}
}

func TestRuntimeErrorsC4(t *testing.T) {
	old := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = old })
	r := &router{}
	if err := r.serve(context.Background(), ":bad"); err == nil {
		t.Fatal("invalid runtime URL accepted")
	}
	for _, mode := range []string{"read", "invalid id", "post", "get", "answered"} {
		t.Run(mode, func(t *testing.T) {
			reads := 0
			http.DefaultClient = &http.Client{Transport: transportC4(func(req *http.Request) (*http.Response, error) {
				if req.Method == "POST" {
					if mode == "answered" {
						return responseC4(200, ""), nil
					}
					return nil, errors.New("post failed")
				}
				reads++
				if mode == "get" || reads > 1 {
					return nil, errors.New("runtime disconnected")
				}
				res := responseC4(200, "{}")
				res.Header.Set("Lambda-Runtime-Aws-Request-Id", "id")
				if mode == "read" {
					res.Body = brokenBodyC4{}
				}
				if mode == "invalid id" {
					res.Header.Set("Lambda-Runtime-Aws-Request-Id", "\n")
				}
				return res, nil
			})}
			if err := r.serve(context.Background(), "http://runtime/"); err == nil {
				t.Fatal("runtime failure ignored")
			}
		})
	}
}

func TestDialAndForwardC4(t *testing.T) {
	c := &Ctx{Context: context.Background(), log: &Logger{}}
	if _, err := c.DialContext(c, "udp", "example:53"); err == nil || !strings.Contains(err.Error(), "only tcp") {
		t.Fatalf("UDP = %v", err)
	}
	for _, endpoint := range []string{"", ":bad", "http://127.0.0.1:1"} {
		c.egressURL = endpoint
		if _, err := c.DialContext(c, "tcp", "example:80"); err == nil {
			t.Fatalf("dial %s accepted", endpoint)
		}
	}
	for _, mode := range []string{"malformed", "refused", "upgrade"} {
		t.Run(mode, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Glxymesh-Connect") != "example:80" || r.Header.Get("Authorization") != "Bearer grant" {
					t.Errorf("headers = %v", r.Header)
				}
				if mode == "refused" {
					w.WriteHeader(403)
					io.WriteString(w, `{"error":"blocked"}`)
					return
				}
				conn, buf, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.Close()
				if mode == "malformed" {
					buf.WriteString("invalid\r\n\r\n")
					buf.Flush()
					return
				}
				buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: glxymesh-tcp\r\n\r\nhello")
				buf.Flush()
				io.Copy(conn, buf)
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			c := &Ctx{Context: ctx, egressURL: srv.URL, token: "grant", log: &Logger{}}
			conn, err := c.DialContext(ctx, "tcp", "example:80")
			if mode != "upgrade" {
				if err == nil {
					conn.Close()
					t.Fatal("bad handshake accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			b := make([]byte, 5)
			if _, err := io.ReadFull(conn, b); err != nil || string(b) != "hello" {
				t.Fatalf("buffered read = %q, %v", b, err)
			}
			closeWrite(conn)
			conn.Close()
			c.Context = context.Background()
			local, err := c.Forward("example:80")
			if err != nil {
				t.Fatal(err)
			}
			defer c.end()
			peer, err := net.DialTimeout("tcp", local, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer peer.Close()
			peer.SetDeadline(time.Now().Add(time.Second))
			if _, err := io.ReadFull(peer, b); err != nil || string(b) != "hello" {
				t.Fatalf("forward greeting = %q, %v", b, err)
			}
			if _, err := peer.Write([]byte("echo!")); err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadFull(peer, b); err != nil || string(b) != "echo!" {
				t.Fatalf("forward echo = %q, %v", b, err)
			}
			closeWrite(peer)
		})
	}
	a, b := net.Pipe()
	closeWrite(&bufferedConn{Conn: a, r: bufio.NewReader(a)})
	b.Close()
}

func TestForwardFailuresC4(t *testing.T) {
	c := &Ctx{Context: context.Background(), log: &Logger{}}
	address, err := c.Forward("example:80")
	if err != nil {
		t.Fatal(err)
	}
	defer c.end()
	peer, err := net.DialTimeout("tcp", address, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	peer.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := peer.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("failed forwarding connection = %v", err)
	}
	lines, _ := c.log.drain()
	if len(lines) != 1 || !strings.Contains(lines[0].Message, "no egress gateway") {
		t.Fatalf("forward log = %v", lines)
	}
	old := listen
	t.Cleanup(func() { listen = old })
	listen = func(string, string) (net.Listener, error) { return nil, errors.New("listener unavailable") }
	if address, err := c.Forward("example:80"); address != "" || err == nil || err.Error() != "listener unavailable" {
		t.Fatalf("listen failure = %q, %v", address, err)
	}
}
