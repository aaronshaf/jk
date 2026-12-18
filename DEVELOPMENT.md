# Development

jk is a Go CLI (module `github.com/aaronshaf/jk`). It replaced a TypeScript implementation in
v1.0.0; see [CHANGELOG.md](CHANGELOG.md). The v0.x TypeScript sources are in git
history (tag `v1.0.0^`).

## Layout

```
cmd/jk/             main: signal handling, exit code
internal/apperr/    error kinds and exit codes
internal/config/    ~/.config/jk/config.json (XDG), profiles, auth header
internal/jenkins/   locator parsing, HTTP client, operations, response types
internal/mcp/       stdio MCP server: tools, resources, prompts, events
internal/output/    human, JSON and XML renderers
internal/cli/       cobra commands, help text, embedded JSON schema
internal/watch/     poll and diff logic for `jk watch`
internal/platform/  clipboard and notifications
internal/fakejenkins/  in-memory Jenkins for tests (synthetic data only)
scripts/            local-jenkins.sh and the Docker sandbox image
testdata/           locator corpus recorded from the v0.x TypeScript parser
```

Code is grouped by what it touches, not by when it was added:

- `internal/jenkins/`: `builds.go`, `pipeline.go` (wfapi runs, stages, inputs), `jobs.go`, `queue.go`,
  `agents.go`, `views.go`, `system.go` (plugins, users, credentials, load, raw API). `client.go` is
  the HTTP client; `client_extended.go` has raw and POST helpers.
- `internal/cli/`: one `*_cmds.go` file per area (`jobs_cmds.go`, `builds_cmds.go`, ...),
  `cmdutil.go` for shared output helpers and `paging.go` for `--limit`/`--offset`.
- `internal/mcp/`: tool definitions in `tools.go`, `tools_extra.go` and `tools_100.go`; shared
  schema types in `schema.go`, argument helpers in `args.go`, list paging in `paging.go`.

## Common tasks

```bash
make tools                # one-time: install the pinned golangci-lint
make verify               # lint, race tests, 100% coverage gate, fuzz smoke, cross-compile
make integration-jenkins  # live tests against an isolated Docker Jenkins
make lint                 # gofmt, go mod tidy, go vet, golangci-lint
make cover                # coverage gate only
go build -o jk ./cmd/jk
```

`make verify` runs what CI runs, so run it before pushing. Statement coverage is held at 100%:
`make cover` fails on any uncovered statement. Add tests with new code instead of lowering the gate.

### Local Docker Jenkins safety guards

`make integration-jenkins` enforces 6 safety layers so it never touches real Jenkins or user config:
1. **Isolated ephemeral container** — starts a fresh local Docker Jenkins container with no host state.
2. **Environment scrubbing** — unsets `JENKINS_URL`, `JENKINS_USERNAME`, `JENKINS_API_TOKEN`, and `JK_PROFILE`.
3. **Isolated config path** — uses a temporary `HOME` and config instead of `~/.config/jk/config.json`.
4. **Synthetic fixtures only** — seeds only synthetic jobs/builds; no real Jenkins data.
5. **Localhost-only binding** — binds only to a local ephemeral port.
6. **Automatic teardown** — stops and removes the container and temp files on exit.

Pick the Jenkins base image with `JENKINS_BASE_IMAGE`, for example
`make integration-jenkins JENKINS_BASE_IMAGE=jenkins/jenkins:lts-jdk17`.

Version at build time: `go build -ldflags "-X github.com/aaronshaf/jk/internal/cli.Version=v1.0.0" ./cmd/jk`.
`go install ...@vX.Y.Z` picks the version up from build info automatically.

## Tests

- `internal/cli` tests drive `Execute` against `internal/fakejenkins` or a small `httptest` server
  and assert stdout, stderr and exit codes. Add a case there for every new flag or error path.
- `internal/jenkins` tests use `httptest` servers. Nothing in the unit tests may reach a real host.
- `internal/jenkins/locator_test.go` replays `testdata/locator_corpus.json`, recorded from the v0.x
  TypeScript parser. Add cases by hand; change expectations only when you intend to change locator
  behavior.
- `internal/mcp/contract_test.go` builds a command line for every MCP tool and checks that the
  command and every flag exist in the CLI. It fails when a command or flag is renamed or removed.
- Live tests are behind the `integration` build tag and run in the Docker sandbox.
- `internal/cli/schema.json` is the output of `jk schema` and must be updated by hand when a
  `--json` shape changes, together with the structs in `internal/output`.

## Adding a list command

1. Return a slice from an `Operations` method in `internal/jenkins`.
2. In the command, add `var pg pageFlags`, call `addPageFlags(cmd, &pg, "<things>")` and wrap the
   result in `paginate(env, items, pg)`. Flag validation runs before any request.
3. For lists that can be large, page on the server instead (see `JobsPage` and `BuildsPage`).
4. Add the tool name to `listTools` in `internal/mcp/paging.go` so it gains `limit` and `offset`.
5. Output shape must not change: paging notes go to stderr.

## Rules of thumb

- Return `*apperr.Error` with the right `Kind`; `main` maps it to an exit code. Only
  `cmd/jk/main.go` calls `os.Exit`.
- Write to `Env.Stdout` and `Env.Stderr`, never to `os.Stdout` directly.
- Pipeline paths are stored decoded (`pipelines/Team Apps/job`) and encoded per segment when
  building request URLs. Never concatenate and re-parse locator strings; pass `PipelineInfo`.
- No real Jenkins data in tests or fixtures.

## Continuous integration

`.github/workflows/go.yml` runs on pull requests and on `main`. A `changes` job decides which heavy
jobs a pull request needs. `lint`, `unit` (race tests and the coverage gate), `fuzz` and
`cross-compile` run in parallel. `integration-jenkins-pr` runs the live suite against one Jenkins
image when API, CLI or MCP code changed. After merge, `test-macos` and
`integration-jenkins-matrix` (LTS JDK 21 and 17) also run. A manual run can pick one image.

`ci-ok` is the single required check on `main`: skipped jobs pass, failed or cancelled jobs fail
it. Merge when it is green.

Other workflows:

- `security.yml`: `govulncheck` on pull requests, `main` and weekly, using the newest Go patch release.
- `nightly.yml`: the live suite against newer Jenkins lines and a long fuzz run. Failing fuzz inputs
  are uploaded as an artifact.
- `release.yml`: see Releasing.

Actions are pinned to commit SHAs and Dependabot updates them weekly, along with Go modules and the
sandbox base image. The sandbox image is cached for a week by `.github/actions/jenkins-sandbox`.
Keep `GOLANGCI_LINT_VERSION` in the Makefile and the version in `go.yml` the same.

## Releasing

Push a tag like `v1.2.0` on `main`. `.github/workflows/release.yml` runs the tests, then GoReleaser
builds darwin, linux and windows archives (amd64 and arm64) with `CGO_ENABLED=0`, writes
`checksums.txt` and publishes a GitHub release with generated notes. Try it locally with
`go run github.com/goreleaser/goreleaser/v2@latest release --snapshot --clean`.
