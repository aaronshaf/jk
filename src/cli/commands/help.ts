import { bold, cyan, gray } from "../formatters/colors.ts";

/**
 * Help command - display usage information
 */
export const showHelp = (command?: string): void => {
  if (command === "setup") {
    showSetupHelp();
  } else if (command === "build") {
    showBuildHelp();
  } else if (command === "builds") {
    showBuildsHelp();
  } else if (command === "failures") {
    showFailuresHelp();
  } else if (command === "console") {
    showConsoleHelp();
  } else if (command === "watch") {
    showWatchHelp();
  } else if (command === "stop") {
    showStopHelp();
  } else if (command === "retrigger") {
    showRetriggerHelp();
  } else if (command === "schema") {
    showSchemaHelp();
  } else {
    showGeneralHelp();
  }
};

const showGeneralHelp = (): void => {
  console.log(`
${bold("jk - Modern Jenkins CLI")}

${bold("Usage:")}
  jk ${cyan("<command>")} ${gray("[options]")}

${bold("Commands:")}
  ${cyan("setup")}                    Interactive setup wizard for configuration
  ${cyan("build")} <build>            Show build information and status
  ${cyan("builds")} <job>             List recent builds for a job
  ${cyan("failures")} <build>         Show failed nodes in a build
  ${cyan("console")} <build> <node-id>
                              Get console output for a specific node
  ${cyan("watch")} <pipeline>...      Monitor pipelines for new failures
  ${cyan("stop")} <build>            Stop a running build
  ${cyan("retrigger")} <build>       Replay a build (or restart from a stage)
  ${cyan("schema")}                   Output JSON Schema for each command's --json output
  ${cyan("help")} [command]           Show help for a command

${bold("Global Options:")}
  --verbose, -v      Show detailed error information
  --help, -h         Show help

${bold("Examples:")}
  jk setup
  jk build pipelines/MyProject/main/123
  jk failures --recursive pipelines/MyProject/main/123
  jk console pipelines/MyProject/main/123 node-456

${bold("Stdin Piping:")}
  All commands that accept a locator can read it from stdin:
  echo "123" | jk build
  echo "pipelines/MyProject/main/123" | jk failures
  pbpaste | jk console

${bold("Locator Formats:")}
  Full URL:          https://jenkins.example.com/job/MyProject/123/
  Pipeline URL:      https://jenkins.example.com/.../pipelines/MyProject/runs/123
  Pipeline path:     pipelines/MyProject/main/123
  Pipeline with runs: pipelines/MyProject/main/runs/123

For more information on a specific command, run: ${cyan("jk help <command>")}
`);
};

const showSetupHelp = (): void => {
  console.log(`
${bold("jk setup")}

Interactive setup wizard to configure Jenkins credentials.

${bold("Usage:")}
  jk setup

${bold("What it does:")}
  - Prompts for Jenkins base URL
  - Prompts for username
  - Prompts for API token
  - Saves configuration to ~/.config/jk/config.json

${bold("Getting a Jenkins API Token:")}
  1. Log in to Jenkins in your browser
  2. Click your username (top-right corner)
  3. Click "Configure"
  4. Scroll to "API Token" section
  5. Click "Add new Token" or "Generate"
  6. Give it a name (e.g., "jk-cli")
  7. Click "Generate" and copy the token immediately

${bold("Note:")}
  Your credentials are stored in plain text.
  Make sure to set appropriate file permissions (chmod 600).
`);
};

const showBuildHelp = (): void => {
  console.log(`
${bold("jk build")}

Show build information including all nodes and their status.

${bold("Usage:")}
  jk build <build> [options]
  echo <build> | jk build [options]

${bold("Options:")}
  --verbose, -v      Show detailed node information
  --xml              Output as XML (for LLM consumption)
  --json             Output as JSON
  --help, -h         Show this help

${bold("Examples:")}
  jk build pipelines/MyProject/main/123
  jk build https://jenkins.example.com/job/MyProject/123/
  jk build --verbose pipelines/MyProject/main/123
  jk build --xml pipelines/MyProject/main/123

${bold("Stdin Piping:")}
  echo "pipelines/MyProject/main/123" | jk build
  echo "123" | jk build
  pbpaste | jk build --xml
`);
};

const showBuildsHelp = (): void => {
  console.log(`
${bold("jk builds")}

List recent builds for a Jenkins job (no build number required).

${bold("Usage:")}
  jk builds <job> [options]
  echo <job> | jk builds [options]

${bold("Options:")}
  --limit N          Number of builds to show (default: 5, max: 100)
  --urls             Output only URLs (one per line, for piping)
  --xml              Output as XML (for LLM consumption)
  --json             Output as JSON (for scripting/parsing)
  --verbose, -v      Show commit info for each build
  --help, -h         Show this help

${bold("Examples:")}
  jk builds https://jenkins.example.com/job/MyProject/
  jk builds pipelines/MyProject/main --limit 10
  jk builds --xml pipelines/MyProject/main
  jk builds --json pipelines/MyProject/main
  jk builds --urls pipelines/MyProject/main | head -1

${bold("Stdin Piping:")}
  echo "pipelines/MyProject/main" | jk builds
  pbpaste | jk builds --xml
  jk builds --urls <job> | xargs -I{} jk failures {}
`);
};

const showFailuresHelp = (): void => {
  console.log(`
${bold("jk failures")}

Show failed nodes in a build with optional console output.
By default, recursively traverses sub-builds to find root causes.

${bold("Usage:")}
  jk failures <build> [options]
  echo <build> | jk failures [options]

${bold("Options:")}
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

${bold("Examples:")}
  jk failures pipelines/MyProject/main/123
  jk failures --shallow pipelines/MyProject/main/123
  jk failures --full pipelines/MyProject/main/123
  jk failures --tail 200 --xml pipelines/MyProject/main/123
  jk failures --grep "ERROR|FATAL" --xml pipelines/MyProject/main/123
  jk failures --smart --xml pipelines/MyProject/main/123

${bold("Stdin Piping:")}
  echo "123" | jk failures
  echo "pipelines/MyProject/main/123" | jk failures --xml
  jk failures --xml pipelines/MyProject/main/123 | pbcopy
  pbpaste | jk failures --smart --xml | pbcopy

${bold("Console Output Modes:")}
  (none)             Show failure metadata only (no console output)
  --full             Full console output (can be large!)
  --tail <n>         Last N lines only (recommended: 100-200)
  --grep <pattern>   Only lines matching pattern
  --smart            Auto-extract errors + tail (best for LLMs)

${bold("Traversal Modes:")}
  (default)          Recursive - follows sub-builds to find root causes
  --shallow          Non-recursive - only the specified build
`);
};

const showConsoleHelp = (): void => {
  console.log(`
${bold("jk console")}

Get console output for a specific node in a build.
Output is plain text and can be piped to other commands.

${bold("Usage:")}
  jk console <build> <node-id> [options]
  jk console <blue-ocean-node-url> [options]
  echo <url> | jk console [options]

${bold("Options:")}
  --verbose, -v      Show detailed error information
  --help, -h         Show this help

${bold("Examples:")}
  ${gray("# Traditional format (build + node-id):")}
  jk console pipelines/MyProject/main/123 node-456
  jk console pipelines/MyProject/main/123 node-456 | grep ERROR

  ${gray("# Blue Ocean URL (copy-paste from jk failures output):")}
  jk console https://jenkins.example.com/blue/.../pipelines/MyProject/main/detail/main/154928/pipeline/534
  jk console https://jenkins.example.com/blue/.../pipelines/MyProject/main/detail/main/154928/pipeline/534 | less

${bold("Stdin Piping:")}
  ${gray("# Pipe URL from stdin:")}
  echo "https://jenkins.example.com/blue/.../pipeline/534" | jk console
  pbpaste | jk console | grep -i error
  jk failures --format xml pipelines/MyProject/main/123 | grep -oP 'url="\\K[^"]+' | head -1 | jk console

${bold("Tip:")}
  Run ${cyan("jk failures <build>")} to see all failed nodes with URLs,
  then copy-paste any URL directly into ${cyan("jk console <url>")}
`);
};

const showStopHelp = (): void => {
  console.log(`
${bold("jk stop")}

Stop a running Jenkins build.

${bold("Usage:")}
  jk stop <build>
  echo <build> | jk stop

${bold("Options:")}
  --xml              Output result as XML
  --json             Output result as JSON
  --verbose, -v      Include URL and cause in error output
  --help, -h         Show this help

${bold("Examples:")}
  jk stop https://jenkins.example.com/job/MyProject/job/main/1234/
  ger extract-url "build-summary-report" | tail -1 | jk stop

${bold("Stdin Piping:")}
  echo "pipelines/MyProject/main/123" | jk stop
  pbpaste | jk stop
`);
};

const showRetriggerHelp = (): void => {
  console.log(`
${bold("jk retrigger")}

Replay a build with the same SCM revision and parameters,
or restart a Declarative Pipeline from a specific stage.

${bold("Usage:")}
  jk retrigger <build>
  jk retrigger --stage "Stage Name" <build>
  echo <build> | jk retrigger

${bold("Options:")}
  --stage <name>     Restart from a named stage (Declarative Pipelines only)
  --xml              Output result as XML
  --json             Output result as JSON
  --verbose, -v      Include URL and cause in error output
  --help, -h         Show this help

${bold("Examples:")}
  jk retrigger https://jenkins.example.com/job/MyProject/job/main/1234/
  jk retrigger --stage "JavaScript Tests" https://jenkins.example.com/job/MyProject/job/main/1234/
  ger extract-url "build-summary-report" | tail -1 | jk retrigger

${bold("Stdin Piping:")}
  echo "pipelines/MyProject/main/123" | jk retrigger
  pbpaste | jk retrigger

${bold("Notes:")}
  --stage only works on Declarative Pipelines.
  Use ${cyan("jk build <url>")} to see stage names in a build.
`);
};

const showSchemaHelp = (): void => {
  console.log(`
${bold("jk schema")}

Output JSON Schema (draft-07) for each command's ${cyan("--json")} output.

${bold("Usage:")}
  jk schema

${bold("Notes:")}
  The ${cyan("console")} command is excluded — it outputs raw text with no ${cyan("--json")} mode.
  The ${cyan("failures")} schema uses $defs for the recursive subBuilds field.
`);
};

const showWatchHelp = (): void => {
  console.log(`
${bold("jk watch")}

Monitor one or more Jenkins pipelines for new failures.
Sends system notifications when builds fail and displays a live status.

${bold("Usage:")}
  jk watch <pipeline>... [options]

${bold("Options:")}
  --interval N       Seconds between polls (default: 60, min: 10)
  --limit N          Number of recent builds to check (default: 20)
  --no-notify        Disable system notifications
  --quiet            Minimal output (no status display)
  --help, -h         Show this help

${bold("Keyboard Controls:")}
  ${cyan("c")}    Copy latest failure (smart XML) to clipboard
  ${cyan("r")}    Refresh immediately
  ${cyan("q")}    Quit

${bold("Examples:")}
  ${gray("# Watch a single pipeline:")}
  jk watch https://jenkins.example.com/job/MyProject/job/main/

  ${gray("# Watch multiple pipelines:")}
  jk watch \\
    https://jenkins.example.com/job/MyProject/job/main-postmerge/ \\
    https://jenkins.example.com/job/MyProject/job/nightly/

  ${gray("# Custom interval (30 seconds):")}
  jk watch --interval 30 https://jenkins.example.com/job/MyProject/

  ${gray("# Silent mode (notifications only):")}
  jk watch --quiet https://jenkins.example.com/job/MyProject/

${bold("Behavior:")}
  - On startup, records the latest build ID for each pipeline
  - Only alerts on NEW failures (builds that fail after watch starts)
  - Press ${cyan("c")} to copy the latest failure's smart analysis to clipboard
    (equivalent to ${cyan("jk failures --smart --xml")})

${bold("Notifications:")}
  - macOS: Native notifications via osascript (with sound)
  - Linux: notify-send (requires libnotify)
`);
};
