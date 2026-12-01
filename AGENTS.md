# Agent Instructions for jk

jk is a Go CLI for inspecting Jenkins builds and failures. Read [DEVELOPMENT.md](DEVELOPMENT.md) for
layout and test commands and [CHANGELOG.md](CHANGELOG.md) for behavior changes.

- Go code lives in `cmd/` and `internal/`. The old TypeScript implementation is gone (see git history).
- Output for `--json`, `--xml` and human mode is a public contract. Change it deliberately, note it in
  `CHANGELOG.md` and update `internal/cli/schema.json`.
- Exit codes are listed in `CHANGELOG.md` and the README. Return `*apperr.Error`;
  do not call `os.Exit` outside `cmd/jk`.
- Run `gofmt`, `go vet ./...` and `go test -race ./...` before committing.
- Fixtures and tests use synthetic data only.
