# Agent Instructions for jk

jk is a Go CLI for inspecting Jenkins builds and failures. Read [DEVELOPMENT.md](DEVELOPMENT.md) for
layout and test commands and [docs/adr/](docs/adr/) for the reasoning behind decisions.

- Go code lives in `cmd/` and `internal/`. The TypeScript under `src/` is a legacy reference used
  by the parity test; do not extend it.
- Output for `--json`, `--xml` and human mode is a public contract. Change it only with an ADR and
  update `internal/cli/schema.json`.
- Exit codes follow [ADR 0015](docs/adr/0015-exit-codes-for-scripting.md). Return `*apperr.Error`;
  do not call `os.Exit` outside `cmd/jk`.
- Run `gofmt`, `go vet ./...` and `go test -race ./...` before committing.
- Fixtures and tests use synthetic data only.
