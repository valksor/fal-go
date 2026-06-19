# Contributing to fal-go

Thanks for your interest in contributing! fal-go is a Go client SDK for
[fal.ai](https://fal.ai) — a 1:1 behavioral port of the official Python client.

## Prerequisites

- **Go 1.26+**
- **make**
- **gawk** — required by the import-alias check (`.github/alias.sh`).
  On macOS: `brew install gawk` (Linux distros generally ship gawk as `awk`).
- **lefthook** (optional, for pre-commit hooks):
  `go install github.com/evilmartians/lefthook@latest && lefthook install`

Install the lint/format tools used by `make`:

```bash
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.12.2
go install golang.org/x/vuln/cmd/govulncheck@latest
go install golang.org/x/tools/cmd/goimports@latest
go install mvdan.cc/gofumpt@latest
```

## Getting started

```bash
git clone https://github.com/valksor/fal-go
cd fal-go
go build ./...
make test
```

## Development workflow

```bash
make quality    # gofmt + goimports + gofumpt + go vet + import-alias check + golangci-lint --fix
make test       # go test ./...
make test-race  # go test -race ./...
make vuln       # govulncheck ./...
make ci         # ci-quality + ci-test + build (what CI runs)
```

If you installed lefthook, `fmt`, `lint`, `vuln`, and the alias check run
automatically on commit.

## Code style

- **Import order**: standard library → third-party → local, alphabetical within
  each group. No import aliases unless needed to resolve a conflict.
- **Errors**: wrap with context — `fmt.Errorf("doing X: %w", err)`.
- **Context**: pass `context.Context` as the first argument to cancelable calls.
- **Formatting**: `gofumpt` (with `-extra`) and `goimports`; `make quality`
  applies both.
- **Tests**: live in the subpackage they exercise; the root `fal` package keeps
  only `example_test.go` (runnable godoc examples of the public facade).
- Keep behavioral parity with the Python `fal-client` — this SDK is a deliberate
  1:1 port. Note any intentional divergence in the PR description.

## Backwards compatibility

fal-go is a **published, versioned library**. Follow semantic versioning, update
`CHANGELOG.md` for user-visible changes, and avoid breaking the public API
(including the top-level `fal` facade re-exports) without a major version bump.

## Submitting changes

1. Branch from `master`.
2. Make your change with tests.
3. Ensure `make ci` is green.
4. Open a pull request targeting `master` and fill in the template.
