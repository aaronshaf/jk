# jk

Fast, API-driven Jenkins CLI for inspecting builds and failures. A single static Go binary.

Inspired by prior CLI work done by Evan Battaglia.

## Quick Start

```bash
# 1. Install jk (needs Go 1.23 or newer; make sure $(go env GOPATH)/bin is on your PATH)
go install github.com/aaronshaf/jk/cmd/jk@latest

# 2. Configure your Jenkins server
jk setup

# 3. Inspect failures (recursively finds root causes)
jk failures https://jenkins.example.com/job/MyProject/123/

# 4. Copy-paste any failure URL to get console output
jk console https://jenkins.example.com/blue/.../pipeline/534

# 5. For LLMs: Get XML output with smart filtering
jk failures --smart --xml https://jenkins.example.com/job/MyProject/123/ | pbcopy
```

## Installation

```bash
go install github.com/aaronshaf/jk/cmd/jk@latest
jk --version
jk setup
```

`go install` compiles on your machine, so macOS Gatekeeper never quarantines the binary.
Make sure `$(go env GOPATH)/bin` is on your `PATH`.

**Prebuilt binaries** (no Go needed): download the archive for your OS from the
[Releases](https://github.com/aaronshaf/jk/releases) page, check it against `checksums.txt`, and put
`jk` on your `PATH`. On macOS, a binary downloaded in a browser is quarantined; clear it with
`xattr -d com.apple.quarantine jk`.

**Upgrading from the npm/Bun version (v0.x):** config is unchanged. See
[CHANGELOG.md](CHANGELOG.md) for breaking changes. The main ones: exit codes follow the table
below everywhere and unknown flags are errors.

**Getting a Jenkins API Token:**
1. Log in to Jenkins in your browser
2. Click your username (top-right corner) → "Configure"
3. Scroll to "API Token" section
4. Click "Add new Token" or "Generate"
5. Give it a name (e.g., "jk-cli") and click "Generate"
6. Copy the token immediately (you won't be able to see it again!)

**Setup options:**
- **Direct storage**: Credentials saved to `~/.config/jk/config.json` (file permissions: 600)
- **Environment variables**: Use `JENKINS_USERNAME` and `JENKINS_API_TOKEN` (more secure)

## Commands

### Inspect Builds

```bash
# View build information
jk build pipelines/MyProject/main/123

# View with full URL
jk build https://jenkins.example.com/job/MyProject/123/
```

### List Recent Builds

```bash
# List recent builds for a job (no build number needed)
jk builds pipelines/MyProject/main

# List with full job URL
jk builds https://jenkins.example.com/job/MyProject/

# Show more builds (default: 5, max: 100)
jk builds --limit 10 pipelines/MyProject/main

# Page through older builds, or fetch them all
jk builds --limit 20 --offset 20 pipelines/MyProject/main
jk builds --all pipelines/MyProject/main

# Get structured output for automation
jk builds --format xml pipelines/MyProject/main
jk builds --format json pipelines/MyProject/main

# Output only URLs (useful for piping to other commands)
jk builds --urls pipelines/MyProject/main | head -1 | jk failures
```

### Paging Long Lists

List commands take `--limit N` and `--offset N`: `jobs`, `queue`, `agents`, `views` (and the jobs in
one view), `plugins`, `users`, `credentials`, `runs`, `changes`, `input`, `artifacts` and `tests`
(test cases). `jobs` and `builds` page on the Jenkins server, so a large controller is not read in
full. When more results exist, `jk` prints `More results: ... --offset N` on stderr; stdout and
`--json`/`--xml` output keep their shape. MCP tools for the same lists take `limit` and `offset`,
and the result carries `_meta` with `hasMore` and `nextOffset`.

```bash
jk jobs --limit 50
jk jobs --limit 50 --offset 50
jk plugins --limit 20 --offset 40 --json
```

### Inspect Failures

```bash
# List failed nodes (recursively traverses sub-builds by default)
jk failures pipelines/MyProject/main/456

# Pipe a build URL or path from stdin
echo "pipelines/MyProject/main/456" | jk failures

# Only inspect the specified build (no sub-builds)
jk failures --shallow pipelines/MyProject/main/456

# Show failures with full console output
jk failures --full pipelines/MyProject/main/456

# LLM-optimized output (reduces context window)
jk failures --smart --xml pipelines/MyProject/main/456
jk failures --tail 200 --xml pipelines/MyProject/main/456
jk failures --grep "ERROR|FATAL" --xml pipelines/MyProject/main/456
```

### Console Output

```bash
# Traditional format (locator + node-id)
jk console pipelines/MyProject/main/456 node-123

# Copy-paste Blue Ocean URLs directly from failures output
jk console https://jenkins.example.com/blue/.../pipelines/MyProject/main/detail/main/154928/pipeline/534

# Pipe URL from stdin
echo "https://jenkins.example.com/blue/.../pipeline/534" | jk console

# Pipe to other tools
jk console <url> | grep ERROR
jk console <url> | less
```

**Pro tip:** Run `jk failures` to see all failed nodes with URLs, then copy-paste any URL directly into `jk console`.

### Watch for Failures

Monitor one or more pipelines for new failures with live notifications:

```bash
# Watch a single pipeline
jk watch https://jenkins.example.com/job/MyProject/job/main/

# Watch multiple pipelines
jk watch \
  https://jenkins.example.com/job/MyProject/job/main/ \
  https://jenkins.example.com/job/MyProject/job/nightly/

# Custom poll interval (default: 60s)
jk watch --interval 30 https://jenkins.example.com/job/MyProject/

# Quiet mode (notifications only, no terminal UI)
jk watch --quiet https://jenkins.example.com/job/MyProject/
```

**Keyboard controls:**
- `c` - Copy latest failure's smart XML analysis to clipboard
- `r` - Refresh immediately
- `q` - Quit

**Features:**
- System notifications when builds fail (macOS/Linux)
- Live countdown timer until next check
- Press `c` to copy failure details (same as `jk failures --smart --xml`)
- Only alerts on NEW failures (after watch starts)

## Exit Codes

| Code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | Failures found (`jk failures`) |
| 2 | Configuration error (run `jk setup`) |
| 3 | Authentication error |
| 4 | Network error |
| 5 | Build or node not found |
| 64 | Invalid usage or locator |
| 70 | Internal error |
| 74 | Could not write output |

## Troubleshooting

`jk doctor` checks the config file, credentials, the Jenkins URL, TLS, your API token and the Blue
Ocean plugin, and says how to fix whatever fails. `jk doctor <build>` also reads one build.

```bash
jk doctor
jk doctor --json     # machine-readable
```

## Machine-readable errors

With `--json`, `--xml` or `--format`, a failing command prints its error to stderr in that format
and exits with the code above, so scripts never have to parse prose:

```json
{"status": "error", "action": "failures", "message": "Build not found: pipelines/MyProject/main/999"}
```

`-v` adds `url` and `cause`. `jk schema` includes the `error` shape.

## Shell completion

```bash
source <(jk completion bash)                       # bash
jk completion zsh > "${fpath[1]}/_jk"              # zsh
jk completion fish > ~/.config/fish/completions/jk.fish
```

Completes commands, flags and values like `--format json|xml`.

## Key Features

### XML Output for LLMs

```bash
jk build --xml pipelines/MyProject/main/123
jk failures --xml pipelines/MyProject/main/456
```

XML output is optimized for consumption by LLMs (Claude, etc.) and provides structured, easily parseable build data.

**Console output filtering** (avoids context window explosions):
- `--smart`: Last 100 lines + all error/fail/exception lines (recommended for LLMs)
- `--tail <n>`: Last N lines only
- `--grep <pattern>`: Lines matching regex pattern
- `--full`: Full console output (can be very large)

All filters apply **per failed node** - when using `--recursive`, each sub-build failure is filtered individually.

**Example LLM workflow:**
```bash
# Extract failures for debugging
jk failures --smart --xml <build> | pbcopy
# Paste into Claude Code for analysis
```

### Flexible Locator Formats

jk accepts multiple formats for identifying builds:

**Build locators:**
- **Full Jenkins URL**: `https://jenkins.example.com/job/MyProject/123/`
- **Pipeline URL**: `https://jenkins.example.com/.../pipelines/MyProject/runs/123`
- **Pipeline path**: `pipelines/MyProject/main/123`
- **Pipeline with runs**: `pipelines/MyProject/main/runs/123`
- **Blue Ocean browser URL**: `https://jenkins.example.com/blue/organizations/jenkins/Folder%2FJob/detail/Job/123/pipeline`
  (folders are separated by `%2F`; for a multibranch job the branch segment is the branch name)

**Node URLs** (for `jk console`):
- **Blue Ocean node URL**: `https://jenkins.example.com/blue/organizations/jenkins/Folder%2FJob/detail/Job/123/pipeline/45`
  or `https://jenkins.example.com/blue/.../pipelines/Project/Branch/detail/Branch/BuildNumber/pipeline/NodeId`
- **Traditional**: `<locator> <node-id>` (still supported)

### Recursive Failure Inspection (Default)

**By default**, `jk failures` recursively traverses sub-builds to find root causes:

```bash
# Follows sub-builds automatically
jk failures pipelines/MyProject/main/456

# Explicitly request recursive (same as default)
jk failures --recursive pipelines/MyProject/main/456

# Opt out of recursion with --shallow
jk failures --shallow pipelines/MyProject/main/456
```

When a parent build triggers sub-builds (e.g., MyProject/main → test-suites/JS), the tool automatically gathers failures from all levels. This ensures you see the actual test failures instead of just "wrapper failed" messages.

Combine with filtering for optimal LLM analysis:
```bash
jk failures --tail 200 --xml pipelines/MyProject/main/456
```

## More Commands

Run `jk help` for the full list and `jk help <command>` for one command.

| Area | Commands |
|------|----------|
| Builds | `build`, `builds`, `failures`, `console`, `watch`, `stop`, `retrigger`, `tests`, `artifacts`, `changes`, `stages`, `runs`, `input` |
| Jobs | `jobs`, `job` (config, enable, disable, rename, delete, create, copy, scan), `folder`, `trigger`, `queue` |
| Controller | `agents`, `label`, `views`, `users`, `plugins`, `credentials` (metadata only), `fingerprint`, `system`, `server`, `script` |
| Raw access | `api <method> <path>` sends an authenticated REST request |
| Setup | `setup`, `profiles`, `doctor`, `schema`, `completion` |

Most list commands page with `--limit` and `--offset` (see [Paging Long Lists](#paging-long-lists)).

## Profiles

Keep several Jenkins servers in one config and pick one per command with `--profile <name>` or
`JK_PROFILE`. Manage them with `jk profiles [list|use|delete]`.

## MCP Server

`jk mcp` runs a stdio [Model Context Protocol](https://modelcontextprotocol.io) server. Add
`--read-only` to expose only tools that cannot change anything.

- **Tools**: one typed tool per command, such as `jenkins_builds` and `jenkins_failures`, each with
  an `outputSchema`. List tools take `limit` and `offset` and return `_meta.hasMore` and
  `_meta.nextOffset`.
- **Resources**: `jenkins://` URIs for server info, jobs, queue, agents, views, users, load,
  credential metadata and profiles. Templates cover one job and one build's info, failures, tests,
  stages and changes. `jenkins://schema/types.d.ts`, `tools.json` and `cli.json` describe the
  tools and output shapes. Resources support subscriptions.
- **Prompts**: `diagnose-failure`, `triage-job` and `monitor-build`.
- **Events** (SEP-3415): `events/list`, `events/poll` and `events/stream` for build and queue changes.
  `--poll-interval` sets the polling cadence (minimum 5s).
- **Completion and progress**: `completion/complete` for job, view, agent and profile names,
  progress notifications, and RFC 5424 log notifications.

```bash
claude mcp add jenkins -- jk mcp --read-only
```

## Local Testing

`make integration-jenkins` runs the CLI and MCP server against a throwaway Jenkins in Docker with
synthetic jobs. It never reads your config or contacts a real server. See
[DEVELOPMENT.md](DEVELOPMENT.md) for the safety guards.

## Documentation

- [**Development Guide**](DEVELOPMENT.md) - Layout, tests, CI, and contributing
- [**Changelog**](CHANGELOG.md) - Behavior changes by release
- [**Agent Instructions**](AGENTS.md) - Instructions for AI code assistants

## Upgrading

```bash
go install github.com/aaronshaf/jk/cmd/jk@latest
```

## License

MIT
