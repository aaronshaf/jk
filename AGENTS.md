# Agent Instructions for jk

jk is a Go CLI for inspecting and managing Jenkins builds, jobs and controllers, with a stdio MCP
server. Read [DEVELOPMENT.md](DEVELOPMENT.md) for layout, tests and CI and [CHANGELOG.md](CHANGELOG.md)
for behavior changes.

- Go code lives in `cmd/` and `internal/`. The old TypeScript implementation is gone (see git history).
- Output for `--json`, `--xml` and human mode is a public contract. Change it deliberately, note it in
  `CHANGELOG.md` and update `internal/cli/schema.json`.
- Exit codes are listed in `CHANGELOG.md` and the README. Return `*apperr.Error`;
  do not call `os.Exit` outside `cmd/jk`.
- Run `make verify` before pushing (run `make tools` once for golangci-lint). It matches CI and holds
  statement coverage at 100%, so add tests with new code.
- Commands that list things take `--limit` and `--offset` (see "Adding a list command" in
  DEVELOPMENT.md). A new MCP tool needs a matching CLI command; the contract test checks this.
- Fixtures and tests use synthetic data only. Tests and the sandbox must never reach a real Jenkins:
  use `httptest`, `internal/fakejenkins`, or `make integration-jenkins`.
- Merge when the `ci-ok` check is green.
