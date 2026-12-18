// Code generated from the TypeScript help text, then edited by hand. Markers:
// «b:..» bold, «c:..» cyan, «g:..» gray.
package cli

var helpTexts = map[string]string{
	"general": `
«b:jk - Modern Jenkins CLI»

«b:Usage:»
  jk «c:<command>» «g:[options]»

«b:Commands:»
  «c:setup»                    Interactive setup wizard for configuration
  «c:build» <build>            Show build information and status (--info, --description, --keep-log)
  «c:builds» <job>             List recent builds for a job
  «c:failures» <build>         Show failed nodes in a build
  «c:console» <build> [node]   Get console output for a node or full build (--classic, --follow)
  «c:watch» <pipeline>...      Monitor pipelines for new failures
  «c:stop» <build>            Stop a running build
  «c:retrigger» <build>       Replay a build (or restart from a stage)
  «c:jobs» [folder]            List jobs and folders
  «c:job» <job>               Inspect job metadata, config.xml, create/copy/rename/delete, or scan
  «c:folder» <name>           Create a CloudBees Folder
  «c:runs» <job>              List pipeline runs via /wfapi/runs (no Blue Ocean required)
  «c:changes» <build>         List SCM changesets for a build
  «c:trigger» <job>           Trigger a build (-p KEY=VAL, --wait, --wait-complete)
  «c:queue» [cancel <id>]      Inspect or cancel items in the build queue
  «c:tests» <build>           Show JUnit/xUnit test results (--failed)
  «c:artifacts» <build>       List or download archived build artifacts (--download, --zip)
  «c:stages» <build>          Show pipeline stages, detail, or logs via wfapi
  «c:input» <build>           List, approve (--proceed), or abort (--abort) pipeline inputs
  «c:agents»                   List/inspect controller & agent nodes, logs, config, or toggle offline
  «c:label» <name>            Inspect an agent label's executors and nodes
  «c:views» [name]            List, inspect, or manage Jenkins views
  «c:users» [id]              Inspect current user (--me), a user, or list users
  «c:plugins»                  List installed Jenkins plugins (--updates, --install)
  «c:credentials»              List system credential metadata or domains (never secrets)
  «c:fingerprint» <md5>       Inspect an artifact fingerprint
  «c:script» [groovy]         Run an admin Groovy script on the controller (/scriptText)
  «c:system»                   Inspect load (--load) or manage quiet-down / restart / reload
  «c:server»                   Show Jenkins controller version and status
  «c:api» <method> <path>      Send a raw authenticated Jenkins REST API request
  «c:profiles» [list|use|delete]
                              Manage named Jenkins server profiles
  «c:mcp»                      Run the built-in MCP JSON-RPC 2.0 server (with SEP-3415 events)
  «c:schema»                   Output JSON Schema for each command's --json output
  «c:doctor»                   Check configuration, connectivity and credentials
  «c:completion»               Generate a shell completion script
  «c:help» [command]           Show help for a command

«b:Global Options:»
  --profile <name>   Named profile from ~/.config/jk/config.json (or JK_PROFILE)
  --verbose, -v      Show detailed error information
  --help, -h         Show help
  --version          Show version

«b:Exit Codes:»
  0   Success
  1   Failures found (jk failures)
  2   Configuration error (run jk setup)
  3   Authentication error
  4   Network error
  5   Build or node not found
  64  Invalid usage or locator
  70  Internal error
  74  Could not write output

«b:Examples:»
  jk setup
  jk build pipelines/MyProject/main/123
  jk failures --recursive pipelines/MyProject/main/123
  jk console pipelines/MyProject/main/123 node-456

«b:Stdin Piping:»
  All commands that accept a locator can read it from stdin:
  echo "pipelines/MyProject/main/123" | jk failures
  pbpaste | jk console

«b:Locator Formats:»
  Full URL:          https://jenkins.example.com/job/MyProject/123/
  Pipeline URL:      https://jenkins.example.com/.../pipelines/MyProject/runs/123
  Pipeline path:     pipelines/MyProject/main/123
  Pipeline with runs: pipelines/MyProject/main/runs/123

For more information on a specific command, run: «c:jk help <command>»
`,
	"setup": `
«b:jk setup»

Interactive setup wizard to configure Jenkins credentials.

«b:Usage:»
  jk setup

«b:What it does:»
  - Prompts for Jenkins base URL
  - Prompts for username
  - Prompts for API token
  - Saves configuration to ~/.config/jk/config.json

«b:Getting a Jenkins API Token:»
  1. Log in to Jenkins in your browser
  2. Click your username (top-right corner)
  3. Click "Configure"
  4. Scroll to "API Token" section
  5. Click "Add new Token" or "Generate"
  6. Give it a name (e.g., "jk-cli")
  7. Click "Generate" and copy the token immediately

«b:Note:»
  Your credentials are stored in plain text.
  Make sure to set appropriate file permissions (chmod 600).
`,
	"build": `
«b:jk build»

Show build information including all nodes and their status.

«b:Usage:»
  jk build <build> [options]
  echo <build> | jk build [options]

«b:Options:»
  --verbose, -v      Show detailed node information
  --xml              Output as XML (for LLM consumption)
  --json             Output as JSON
  --help, -h         Show this help

«b:Examples:»
  jk build pipelines/MyProject/main/123
  jk build https://jenkins.example.com/job/MyProject/123/
  jk build --verbose pipelines/MyProject/main/123
  jk build --xml pipelines/MyProject/main/123

«b:Stdin Piping:»
  echo "pipelines/MyProject/main/123" | jk build
  pbpaste | jk build --xml
`,
	"builds": `
«b:jk builds»

List recent builds for a Jenkins job (no build number required).

«b:Usage:»
  jk builds <job> [options]
  echo <job> | jk builds [options]

«b:Options:»
  --limit N          Number of builds to show (default: 5, max: 100)
  --offset N         Skip the N newest builds (page through history)
  --all              Fetch every build (ignores --limit)
  --urls             Output only URLs (one per line, for piping)
  --xml              Output as XML (for LLM consumption)
  --json             Output as JSON (for scripting/parsing)
  --verbose, -v      Show commit info for each build
  --help, -h         Show this help

«b:Examples:»
  jk builds https://jenkins.example.com/job/MyProject/
  jk builds pipelines/MyProject/main --limit 10
  jk builds pipelines/MyProject/main --limit 10 --offset 10
  jk builds --xml pipelines/MyProject/main
  jk builds --json pipelines/MyProject/main
  jk builds --urls pipelines/MyProject/main | head -1

«b:Stdin Piping:»
  echo "pipelines/MyProject/main" | jk builds
  pbpaste | jk builds --xml
  jk builds --urls <job> | xargs -I{} jk failures {}
`,
	"failures": `
«b:jk failures»

Show failed nodes in a build with optional console output.
By default, recursively traverses sub-builds to find root causes.

«b:Usage:»
  jk failures <build> [options]
  echo <build> | jk failures [options]

«b:Options:»
  --full             Include full console output for failures
  --shallow          Only inspect the specified build (no sub-builds)
  --recursive, -r    Recursively traverse sub-builds (default behavior)
  --tail <n>         Include last N lines of console output
  --grep <pattern>   Filter console output by pattern (case-insensitive)
  --smart            Smart mode: last 100 lines + all error/fail/exception lines
  --xml              Output as XML (for LLM consumption)
  --json             Output as JSON (for scripting/parsing)
  --verbose, -v      Show detailed error information
  --help, -h         Show this help

«b:Examples:»
  jk failures pipelines/MyProject/main/123
  jk failures --shallow pipelines/MyProject/main/123
  jk failures --full pipelines/MyProject/main/123
  jk failures --tail 200 --xml pipelines/MyProject/main/123
  jk failures --grep "ERROR|FATAL" --xml pipelines/MyProject/main/123
  jk failures --smart --xml pipelines/MyProject/main/123

«b:Stdin Piping:»
  echo "pipelines/MyProject/main/123" | jk failures --xml
  jk failures --xml pipelines/MyProject/main/123 | pbcopy
  pbpaste | jk failures --smart --xml | pbcopy

«b:Console Output Modes:»
  (none)             Show failure metadata only (no console output)
  --full             Full console output (can be large!)
  --tail <n>         Last N lines only (recommended: 100-200)
  --grep <pattern>   Only lines matching pattern
  --smart            Auto-extract errors + tail (best for LLMs)

«b:Traversal Modes:»
  (default)          Recursive - follows sub-builds to find root causes
  --shallow          Non-recursive - only the specified build
`,
	"console": `
«b:jk console»

Get console output for a specific node in a build.
Output is plain text and can be piped to other commands.

«b:Usage:»
  jk console <build> <node-id> [options]
  jk console <blue-ocean-node-url> [options]
  echo <url> | jk console [options]

«b:Options:»
  --verbose, -v      Show detailed error information
  --help, -h         Show this help

«b:Examples:»
  «g:# Traditional format (build + node-id):»
  jk console pipelines/MyProject/main/123 node-456
  jk console pipelines/MyProject/main/123 node-456 | grep ERROR

  «g:# Blue Ocean URL (copy-paste from jk failures output):»
  jk console https://jenkins.example.com/blue/.../pipelines/MyProject/main/detail/main/154928/pipeline/534
  jk console https://jenkins.example.com/blue/.../pipelines/MyProject/main/detail/main/154928/pipeline/534 | less

«b:Stdin Piping:»
  «g:# Pipe URL from stdin:»
  echo "https://jenkins.example.com/blue/.../pipeline/534" | jk console
  pbpaste | jk console | grep -i error
  jk failures --json pipelines/MyProject/main/123 | jq -r '.[0].url' | jk console

«b:Tip:»
  Run «c:jk failures <build>» to see all failed nodes with URLs,
  then copy-paste any URL directly into «c:jk console <url>»
`,
	"stop": `
«b:jk stop»

Stop a running Jenkins build.

«b:Usage:»
  jk stop <build>
  echo <build> | jk stop

«b:Options:»
  --xml              Output result as XML
  --json             Output result as JSON
  --verbose, -v      Include URL and cause in error output
  --help, -h         Show this help

«b:Examples:»
  jk stop https://jenkins.example.com/job/MyProject/job/main/1234/
  ger extract-url "build-summary-report" | tail -1 | jk stop

«b:Stdin Piping:»
  echo "pipelines/MyProject/main/123" | jk stop
  pbpaste | jk stop
`,
	"retrigger": `
«b:jk retrigger»

Replay a build with the same SCM revision and parameters,
or restart a Declarative Pipeline from a specific stage.

«b:Usage:»
  jk retrigger <build>
  jk retrigger --stage "Stage Name" <build>
  echo <build> | jk retrigger

«b:Options:»
  --stage <name>     Restart from a named stage (Declarative Pipelines only)
  --xml              Output result as XML
  --json             Output result as JSON
  --verbose, -v      Include URL and cause in error output
  --help, -h         Show this help

«b:Examples:»
  jk retrigger https://jenkins.example.com/job/MyProject/job/main/1234/
  jk retrigger --stage "JavaScript Tests" https://jenkins.example.com/job/MyProject/job/main/1234/
  ger extract-url "build-summary-report" | tail -1 | jk retrigger

«b:Stdin Piping:»
  echo "pipelines/MyProject/main/123" | jk retrigger
  pbpaste | jk retrigger

«b:Notes:»
  --stage only works on Declarative Pipelines.
  Use «c:jk build <url>» to see stage names in a build.
`,
	"schema": `
«b:jk schema»

Output JSON Schema for each command's «c:--json» output.

«b:Usage:»
  jk schema

«b:Notes:»
  The «c:console» command is excluded: it outputs raw text with no «c:--json» mode.
  The «c:error» entry describes what a command prints to stderr when it fails while run
  with «c:--json» (or «c:--format json»). With «c:--xml» the same fields are XML elements.
`,
	"watch": `
«b:jk watch»

Monitor one or more Jenkins pipelines for new failures.
Sends system notifications when builds fail and displays a live status.

«b:Usage:»
  jk watch <pipeline>... [options]

«b:Options:»
  --interval N       Seconds between polls (default: 60, min: 10)
  --limit N          Number of recent builds to check (default: 20)
  --no-notify        Disable system notifications
  --quiet            Minimal output (no status display)
  --help, -h         Show this help

«b:Keyboard Controls:»
  «c:↑/↓» or «c:k/j»   Select a failure
  «c:c»    Copy the selected failure (smart XML) to clipboard
  «c:r»    Refresh immediately
  «c:q»    Quit

«b:Examples:»
  «g:# Watch a single pipeline:»
  jk watch https://jenkins.example.com/job/MyProject/job/main/

  «g:# Watch multiple pipelines:»
  jk watch \
    https://jenkins.example.com/job/MyProject/job/main-postmerge/ \
    https://jenkins.example.com/job/MyProject/job/nightly/

  «g:# Custom interval (30 seconds):»
  jk watch --interval 30 https://jenkins.example.com/job/MyProject/

  «g:# Silent mode (notifications only):»
  jk watch --quiet https://jenkins.example.com/job/MyProject/

«b:Behavior:»
  - On startup, records the latest build ID for each pipeline
  - Only alerts on NEW failures (builds that fail after watch starts)
  - Press «c:c» to copy the latest failure's smart analysis to clipboard
    (equivalent to «c:jk failures --smart --xml»)

«b:Notifications:»
  - macOS: Native notifications via osascript (with sound)
  - Linux: notify-send (requires libnotify)
`,
	"completion": `
«b:jk completion»

Generate a shell completion script for «c:bash», «c:zsh», «c:fish» or «c:powershell».

«b:Usage:»
  jk completion bash|zsh|fish|powershell

«b:Setup:»
  «c:bash»        source <(jk completion bash)
              # or write it to /etc/bash_completion.d/jk
  «c:zsh»         jk completion zsh > "${fpath[1]}/_jk"   # then restart your shell
  «c:fish»        jk completion fish > ~/.config/fish/completions/jk.fish
  «c:powershell»  jk completion powershell | Out-String | Invoke-Expression

Completes command names, flags and values such as «c:--format json|xml».
`,
	"doctor": `
«b:jk doctor»

Check that jk can reach your Jenkins and that your credentials work. Each failed check says
how to fix it.

«b:Usage:»
  jk doctor [build] [options]

«b:Options:»
  --json             Output the checks as JSON
  --verbose, -v      Show request URLs
  --help, -h         Show this help

«b:Checks:»
  - config file exists, is valid and is private (mode 600)
  - credentials are present (direct or environment variables)
  - the Jenkins URL is reachable and TLS is trusted
  - the API token is accepted, and who it belongs to
  - the Blue Ocean plugin is installed (needed by build, builds, failures, console, watch)
  - an optional build you name can be read

«b:Examples:»
  jk doctor
  jk doctor pipelines/MyProject/main/123
  jk doctor --json

Exit code is 0 when every check passes or only warns, otherwise the code of the first
failure (2 config, 3 auth, 4 network, 5 not found).
`,
}
