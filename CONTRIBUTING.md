# Contributing to the Glxymesh SDKs

Thanks for helping. This repository holds the SDKs for writing [Glxymesh](https://glxymesh.com)
function tools: Go at the root (`glxymesh.com/sdk`), TypeScript in `typescript/`
(`@glxymesh/sdk`) and Python in `python/` (`glxymesh`). Bug reports, fixes, docs and tests are
all welcome.

## How this repository works

The SDKs change together with the platform they talk to, so their source of truth is Glxymesh's
main repository, which is private. When their code changes there, the export here is updated with a
"Sync from glxymesh/glxymesh" commit.

- **Pull requests are welcome here.** We review them here. An accepted change to the SDKs' code
  (`glxy/`, `typescript/src/`, `python/`) isn't merged with the button: a maintainer applies it to
  the main repository with you as the commit author, and the next sync brings it here. Sync commits
  are authored by "Glxymesh". Your pull request is then closed with a link to the sync commit.
- **Some files live only here**, and changes to them are merged here: this guide and the other
  Markdown files at the root, `LICENSE`, `.github/`, and `package.json`, `tsconfig.json` and
  `README.md` in `typescript/`.
- **Don't edit generated files.** `internal/toolv1/` and `typescript/src/gen/` are generated from
  the tool/v1 contract, and each sync rewrites `go.mod` and `go.sum`. If a change needs a contract
  change or a new Go dependency, open an issue first.
- **Keep the three SDKs in step.** Every SDK gives a tool the same `ctx`. A change to the
  behaviour of one (a new `ctx` method, a new error kind) should come with the same change to the
  other two, or with an issue that explains why not. If you only know one language, say so in the
  pull request and we'll port it.

## Before you start

- For a small fix (a typo, a bug with a clear cause, a missing test), just open a pull request.
- For anything bigger (a new API, a behaviour change, a new dependency), open an issue first so
  we can agree on the shape before you spend time on it.
- Look at the [open issues](https://github.com/glxymesh/sdk/issues). Ones labelled
  `good first issue` are a good place to start.

## Set up and test

You need Go (the version in `go.mod` or newer), Node 22 or newer, and
[uv](https://docs.astral.sh/uv/), which fetches Python for you. CI runs these commands on every pull
request, with Node 24 and Python 3.14. Run each from the root of the repository.

```sh
# Go
go vet ./... && go test ./...

# TypeScript
(cd typescript && npm install && npm run build)

# Python
(cd python && uv run --python 3.14 python -m unittest discover -s tests && uv build)
```

To try a change in a real tool, point a project made with `gxmesh init` at your copy, then use
[`gxmesh dev` or `gxmesh call`](https://docs.glxymesh.com/guides/local-development/):

- **Go:** add `replace glxymesh.com/sdk => ../sdk` to the project's `go.mod`.
- **TypeScript:** build the SDK, then run `npm link ../sdk/typescript` in the project.
- **Python:** not possible yet. `gxmesh` runs Python tools with the copy of the SDK it carries, so
  test your change with the unit tests.

This works on your machine only. Hosted tools are built with the SDK the platform ships.

## Pull requests

- One change per pull request, with a title that says what it does.
- Add or update tests for what you changed. The TypeScript SDK has no tests here yet; its CI check is
  the build.
- Run `gofmt` on Go code. Match the style of the surrounding code in TypeScript and Python.
- Public API changes need doc comments; we keep the
  [SDK reference](https://docs.glxymesh.com/reference/sdk/) in sync with them.
- No new runtime dependencies without discussing it in an issue first. The SDKs run inside every
  hosted tool, so they stay small.
- By sending a pull request you agree that your contribution is licensed under the
  [Apache License 2.0](LICENSE), the same as the rest of the repository. Sign off each commit
  (`git commit -s`) to certify the [Developer Certificate of Origin](https://developercertificate.org/).

## Releases

Maintainers tag releases: `vX.Y.Z` for Go, `typescript-vX.Y.Z` for npm and `python-vX.Y.Z` for
PyPI. A sync doesn't publish a release. You don't need to bump versions in your pull request.

## Security

Please don't report security problems in public issues. See [SECURITY.md](SECURITY.md).

## Conduct

Everyone taking part is expected to follow the [Code of Conduct](CODE_OF_CONDUCT.md).
