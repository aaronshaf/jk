# Development

jk is a Go CLI (module `github.com/aaronshaf/jk`). It replaced a TypeScript implementation in
v1.0.0; see [CHANGELOG.md](CHANGELOG.md). The v0.x TypeScript sources are in git
history (tag `v1.0.0^`).

## Layout

```
cmd/jk/             main: signal handling, exit code
internal/apperr/    error kinds and exit codes
internal/config/    ~/.config/jk/config.json (XDG), auth header
internal/jenkins/   locator parsing, HTTP client, operations, response types
internal/output/    human, JSON and XML renderers
internal/cli/       cobra commands, help text, embedded JSON schema
internal/watch/     poll and diff logic for `jk watch`
internal/platform/  clipboard and notifications
internal/fakejenkins/  in-memory Jenkins for tests (synthetic data only)
testdata/           locator corpus recorded from the v0.x TypeScript parser
```

## Common tasks

```bash
make verify               # build, go vet, and go test -race ./...
make integration-jenkins  # run integration tests against an isolated Docker Jenkins
go build -o jk ./cmd/jk
go test -race ./...
go vet ./...
golangci-lint run
```

### Local Docker Jenkins safety guards

`make integration-jenkins` enforces 6 safety layers so it never touches real Jenkins or user config:
1. **Isolated ephemeral container** — starts a fresh local Docker Jenkins container with no host state.
2. **Environment scrubbing** — unsets `JENKINS_URL`, `JENKINS_USERNAME`, `JENKINS_API_TOKEN`, and `JK_PROFILE`.
3. **Isolated config path** — passes a temporary `--config` file instead of `~/.config/jk/config.json`.
4. **Synthetic fixtures only** — seeds only synthetic jobs/builds; no real Jenkins data.
5. **Localhost-only binding** — binds only to a local ephemeral port.
6. **Automatic teardown** — stops and removes the container and temp files on exit.

Version at build time: `go build -ldflags "-X github.com/aaronshaf/jk/internal/cli.Version=v1.0.0" ./cmd/jk`.
`go install ...@vX.Y.Z` picks the version up from build info automatically.

## Tests

- `internal/cli` tests drive `Execute` against `internal/fakejenkins` and assert stdout, stderr and
  exit codes. Add a case there for every new flag or error path.
- `internal/jenkins/locator_test.go` replays `testdata/locator_corpus.json`, recorded from the v0.x
  TypeScript parser. Add cases by hand; change expectations only when you intend to change locator
  behavior.
- `internal/cli/schema.json` is the output of `jk schema` and must be updated by hand when a
  `--json` shape changes, together with the structs in `internal/output`.

## Rules of thumb

- Return `*apperr.Error` with the right `Kind`; `main` maps it to an exit code. Only
  `cmd/jk/main.go` calls `os.Exit`.
- Write to `Env.Stdout` and `Env.Stderr`, never to `os.Stdout` directly.
- Pipeline paths are stored decoded (`pipelines/Team Apps/job`) and encoded per segment when
  building request URLs. Never concatenate and re-parse locator strings; pass `PipelineInfo`.
- No real Jenkins data in tests or fixtures.

## Releasing

Push a tag like `v1.2.0` on `main`. `.github/workflows/release.yml` runs the tests, then GoReleaser
builds darwin, linux and windows archives (amd64 and arm64) with `CGO_ENABLED=0`, writes
`checksums.txt` and publishes a GitHub release with generated notes. Try it locally with
`go run github.com/goreleaser/goreleaser/v2@latest release --snapshot --clean`.
