# Changelog

## 1.2.1 - 2026-12-19

- Release archives now carry a build provenance attestation. Verify one with
  `gh attestation verify <archive> --repo aaronshaf/jk`; see `SECURITY.md`.
- CI and release workflows hardened (read-only test token, no stored checkout credentials, fixed
  choices for manual runs). No change to the `jk` binary's behavior.

## 1.2.0 - 2026-12-19

- **Build requirement**: building from source now needs Go 1.26 or newer (`go.mod` minimum raised by a dependency update). Release binaries are unaffected.

- **Paging**: List commands accept `--limit` and `--offset` (`jobs`, `queue`, `agents`, `views`,
  `plugins`, `users`, `credentials`, `runs`, `changes`, `input`, `artifacts`, `tests`). `builds` gains
  `--offset` and `--all`. `jobs` and `builds` page on the server. A "More results" hint goes to stderr;
  JSON and XML output are unchanged. MCP list tools take `limit` and `offset` and return
  `_meta.hasMore` and `_meta.nextOffset`. `builds` now asks Jenkins for one extra build to detect more.

- **Expanded Jenkins API coverage**: Added commands for `stage-log`, `agent`/`agents`, `label`, `view`/`views`, `user`/`users`, `credentials`, `system` (`--load`, quiet-down, restart), `plugin`, `build` actions, `job` actions, and raw `api` requests.
- **Named profiles**: Added `jk profiles` management and `--profile` / `JK_PROFILE` selection.
- **Stdio MCP server & SEP-3415 events**: Added `jk mcp` (with `--read-only` mode) exposing Jenkins tools, `jenkins://` resources, prompts, and SEP-3415 `events/list`, `events/poll`, and `events/stream` notifications.
- **Local Docker Jenkins harness**: Added `make integration-jenkins` and `make verify` with 6-layer isolation guards.
- **Bug fix**: Fixed `jk retrigger` HTTP 415 Unsupported Media Type error.
- **Internal**: Code is split by area (`internal/jenkins`, `internal/cli`, `internal/mcp`). A contract
  test checks that every MCP tool maps to a real CLI command and flag. `make lint` runs a pinned
  golangci-lint (`make tools` installs it). Statement coverage is held at 100%.
- **CI**: Pull requests run only the jobs their changes need, with a single required `ci-ok` check.
  Added a macOS job, a Jenkins version matrix, nightly long fuzzing, `govulncheck`, Dependabot and
  SHA-pinned actions.

## 1.1.0 - 2026-12-01

- `jk doctor [build]` checks config, credentials, connectivity, TLS, the API token and the Blue
  Ocean plugin, with a fix for each failure. `--json` for scripts.
- `jk completion bash|zsh|fish|powershell` generates shell completions, including `--format` values.
- `--json`, `--xml` and `--format` now apply to errors from `build`, `builds` and `failures` too
  (previously only `stop` and `retrigger`). `jk schema` gains an `error` entry.
- Blue Ocean browser URLs with `%2F` folder separators are accepted for builds, jobs and nodes,
  for example `/blue/organizations/jenkins/Folder%2FJob/detail/Job/123/pipeline/45`.

- `failures` fetches builds and logs in parallel (up to 8 requests at once). Output order is
  unchanged: a build's own failures first, then its sub-builds in link order.
- `--tail`, `--grep` and `--smart` read logs as a stream and keep only what they print, so a
  multi-hundred-megabyte log no longer has to fit in memory. `--full` alone still holds one log
  at a time, up to 256 MB.
- `jk console` streams the log to stdout as it arrives instead of buffering it first.
- GET requests are retried twice on connection resets, timeouts and HTTP 429, 502, 503 and 504,
  honoring `Retry-After`. Writes (`stop`, `retrigger`) are never retried.

## 1.0.x

jk is now a single static Go binary (`go install github.com/aaronshaf/jk/cmd/jk@latest`). The
npm package and its TypeScript library API are retired. The config file
(`~/.config/jk/config.json`) is unchanged, and `--json`, `--xml` and human output are
byte-for-byte identical to 0.x on every success path, except where listed below.

### Breaking changes from 0.x

| Area | Before | Now |
| --- | --- | --- |
| Exit codes | Everything before the command ran exited 1 | The exit codes below are enforced everywhere: 2 config, 3 auth, 4 network, 5 not found, 64 usage, 70 internal. `jk failures` still exits 1 when it finds failures. |
| Flags | Unknown flags and bad values were silently ignored | Strict parsing. Unknown flags, bad values and conflicting `--json`/`--xml`/`--format` exit 64. |
| `--grep` | JavaScript regex with a heuristic ReDoS check | RE2 (linear time, no lookarounds or backreferences). The heuristic check is gone. Patterns over 200 characters are still rejected. |
| `jk failures --tail/--grep/--smart` | Console output fetched but hidden in human mode | Shown in human mode too. |
| `jk build --xml` | A node with `durationInMillis: null` printed `<durationInMillis>null</durationInMillis>` | The element is omitted. |
| CDATA | `]]>` in console output or commit messages broke the XML | Split across two CDATA sections. |
| `jk watch pipelines/...` | Failed node names were empty (trailing-slash locator) | Fixed. |
| Piped stdin | Always read at startup, even when unused | Read only when no locator argument is given. The `echo 123 \| jk build` example in the help never worked and is removed. |
| XML output | ANSI escapes and other control characters in console logs produced invalid XML | Stripped before writing XML (CDATA and text). JSON still carries the raw text. |
| `--smart`, `--grep`, `--tail` | `--smart` silently overrode the others | Mutually exclusive, exit 64. |
| `jk help <unknown>` | Printed general help, exit 0 | Exit 64. |
| Jenkins URL | Only a `http(s)://` prefix check; credentials in the URL were echoed in errors | Must have a host and no credentials, query or fragment; also checked for `JENKINS_URL`. |
| POST redirects | Any non-login redirect counted as success | Only 302/303; 301/307/308 are errors that point at `jenkinsUrl`. |
| `jk watch` | Auth failures and unknown pipelines were hidden | Startup fails when no pipeline can be read for a non-network reason; per-pipeline errors are shown. |
| Timeouts | One 30s limit that also covered downloading the body | 10s connect and 30s to first byte; bodies are limited only by Ctrl-C. |
| `jk watch` alerts | A build still running at poll time raised a watermark, so its later failure never alerted | Finished builds are tracked individually; running builds are rechecked each poll, and builds that finish out of order are not lost. |
| `--tail N`, `--smart` | The final newline counted as a line; `--smart` deduplicated repeated lines in the tail and hoisted error lines to the top | Real line counts; `--smart` is the last 100 lines in order, preceded by earlier error lines. |
| Server strings in human output | Printed raw, so escape sequences in job or stage names reached the terminal | Escape sequences and control characters are stripped in human output. `jk console` stays raw. |
| Response handling | A stalled body hung forever; responses had no size limit | 60s without data aborts the request; JSON is capped at 64 MB and logs at 256 MB. |
| Redirects | Credentials followed a GET redirect to another port or from https to http | Credentials stay on their origin; https to http redirects are refused. |
| Exit codes | An unreadable server response exited 70; `builds` on a missing job exited 4 | 4 and 5. A write error on stdout exits 74. |
| Missing node log | One 404 log aborted the whole `failures` report | The node is listed without console output. |
| Color | Based on stdout only | Per stream, and `NO_COLOR` is honored. |
| `XDG_CONFIG_HOME` | A sibling like `/home/bob-evil` passed the "inside home" check for `/home/bob` | Path-boundary check. |

### Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | Failures found (`jk failures`) |
| 2 | Configuration error |
| 3 | Authentication error |
| 4 | Network error or unexpected server response |
| 5 | Build, job or node not found |
| 64 | Invalid usage or locator |
| 70 | Internal error |
| 74 | Could not write output |
