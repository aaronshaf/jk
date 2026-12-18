package cli

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/jenkins"
	"github.com/aaronshaf/jk/internal/output"
)

// formatFlags are shared by commands with structured output.
type formatFlags struct {
	json   bool
	xml    bool
	format string
}

func addFormatFlags(cmd *cobra.Command, f *formatFlags, withFormat bool) {
	cmd.Flags().BoolVar(&f.json, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&f.xml, "xml", false, "Output as XML")
	if withFormat {
		cmd.Flags().StringVar(&f.format, "format", "", "Output format: json or xml")
		_ = cmd.RegisterFlagCompletionFunc("format", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return []string{"json", "xml"}, cobra.ShellCompDirectiveNoFileComp
		})
		cmd.MarkFlagsMutuallyExclusive("json", "xml", "format")
	} else {
		cmd.Flags().StringVar(&f.format, "format", "", "")
		_ = cmd.Flags().MarkHidden("format")
		cmd.MarkFlagsMutuallyExclusive("json", "xml", "format")
	}
}

// resolve returns "json", "xml" or "human".
func (f formatFlags) resolve() (string, error) {
	switch {
	case f.format == "json" || f.json:
		return "json", nil
	case f.format == "xml" || f.xml:
		return "xml", nil
	case f.format == "":
		return "human", nil
	}
	return "", apperr.New(apperr.KindUsage, "Invalid --format %q: expected json or xml", f.format)
}

func newBuildCmd(env *Env) *cobra.Command {
	var f formatFlags
	var infoMode bool
	var setDesc string
	var toggleKeep, deleteBuild, termBuild, killBuild bool
	cmd := &cobra.Command{
		Use:   "build <build>",
		Short: "Show build information and status",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			verbose, _ := cmd.Flags().GetBool("verbose")
			locator, err := env.locator(cmd.Context(), args, "build", "build")
			if err != nil {
				return err
			}
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			ops, err := env.operations(locator)
			if err != nil {
				return err
			}
			if deleteBuild {
				if err := ops.DeleteBuild(cmd.Context(), locator); err != nil {
					return err
				}
				return printActionOK(env, mode, "build-delete", "Build deleted")
			}
			if termBuild {
				if err := ops.TermBuild(cmd.Context(), locator); err != nil {
					return err
				}
				return printActionOK(env, mode, "build-term", "Build terminated")
			}
			if killBuild {
				if err := ops.KillBuild(cmd.Context(), locator); err != nil {
					return err
				}
				return printActionOK(env, mode, "build-kill", "Build killed")
			}
			if cmd.Flags().Changed("description") {
				if err := ops.SetBuildDescription(cmd.Context(), locator, setDesc); err != nil {
					return err
				}
				return printActionOK(env, mode, "build-description", "Build description updated")
			}
			if toggleKeep {
				if err := ops.ToggleKeepLog(cmd.Context(), locator); err != nil {
					return err
				}
				return printActionOK(env, mode, "build-keep-log", "Toggled keep-log")
			}
			if infoMode {
				info, err := ops.BuildInfo(cmd.Context(), locator)
				if err != nil {
					return err
				}
				switch mode {
				case "json":
					env.println(output.JSON(info))
				case "xml":
					env.println(output.GenericXML("buildInfo", "item", info))
				default:
					fmt.Fprintf(env.Stdout, "%s (%s, building=%v, duration=%s, keepLog=%v)\n",
						output.CleanLine(info.FullDisplayName), info.Result, info.Building,
						output.FormatDuration(float64(info.Duration)), info.KeepLog)
					if info.Description != "" {
						fmt.Fprintf(env.Stdout, "  Description: %s\n", output.CleanLine(info.Description))
					}
					for _, c := range info.Causes {
						fmt.Fprintf(env.Stdout, "  Cause:       %s\n", output.CleanLine(c))
					}
					for _, p := range info.Parameters {
						fmt.Fprintf(env.Stdout, "  Param:       %s=%v\n", p.Name, p.Value)
					}
				}
				return nil
			}
			nodes, err := ops.BuildNodes(cmd.Context(), locator)
			if err != nil {
				return err
			}
			env.printBuild(nodes, mode, verbose)
			return nil
		},
	}
	addFormatFlags(cmd, &f, false)
	cmd.Flags().BoolVar(&infoMode, "info", false, "Fetch classic build metadata (causes, parameters, artifacts, keepLog) in 1 request")
	cmd.Flags().StringVar(&setDesc, "description", "", "Set the build description")
	cmd.Flags().BoolVar(&toggleKeep, "keep-log", false, "Toggle 'keep this build forever'")
	cmd.Flags().BoolVar(&deleteBuild, "delete", false, "Delete this build (POST /doDelete)")
	cmd.Flags().BoolVar(&termBuild, "term", false, "Terminate a stuck pipeline build (POST /term)")
	cmd.Flags().BoolVar(&killBuild, "kill", false, "Force-kill a stuck pipeline build (POST /kill)")
	cmd.MarkFlagsMutuallyExclusive("info", "description", "keep-log", "delete", "term", "kill")
	return cmd
}

func (e *Env) printBuild(nodes []jenkins.BuildNode, mode string, verbose bool) {
	s := e.outStyle()
	switch {
	case mode == "xml":
		e.println(output.NodesXML(nodes))
		return
	case mode == "json":
		e.println(output.NodesJSON(nodes))
		return
	case len(nodes) == 0:
		e.println(s.Yellow("No nodes found for this build."))
		return
	}

	e.println(s.Bold("\nBuild Information:\n"))
	failed, succeeded := 0, 0
	for _, n := range nodes {
		label := "UNKNOWN"
		if n.State != nil {
			label = *n.State
		}
		if n.Result != nil && (*n.Result == "SUCCESS" || *n.Result == "FAILURE" || *n.Result == "UNSTABLE") {
			label = *n.Result
		}
		fmt.Fprintf(e.Stdout, "  %s %s - %s\n", s.Colored(n.Result, output.StatusIcon(n.Result)), output.CleanLine(n.DisplayName), s.Colored(n.Result, label))
		if verbose {
			state := "UNKNOWN"
			if n.State != nil {
				state = *n.State
			}
			e.println(s.Gray("     ID: " + output.CleanLine(n.ID)))
			e.println(s.Gray("     State: " + state))
			if n.DurationInMillis != nil && *n.DurationInMillis != 0 {
				e.println(s.Gray("     Duration: " + output.FormatDuration(*n.DurationInMillis)))
			}
		}
		if n.Result != nil {
			switch *n.Result {
			case "FAILURE":
				failed++
			case "SUCCESS":
				succeeded++
			}
		}
	}
	e.println("")
	e.println(s.Bold("Summary:"))
	fmt.Fprintf(e.Stdout, "  Total nodes: %d\n", len(nodes))
	fmt.Fprintf(e.Stdout, "  %s %d\n", s.Green("Successful:"), succeeded)
	fmt.Fprintf(e.Stdout, "  %s %d\n", s.Red("Failed:"), failed)
	e.println("")
}

func newBuildsCmd(env *Env) *cobra.Command {
	var f formatFlags
	var limit, offset int
	var urls, all bool
	cmd := &cobra.Command{
		Use:   "builds <job>",
		Short: "List recent builds for a job",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			verbose, _ := cmd.Flags().GetBool("verbose")
			locator, err := env.locator(cmd.Context(), args, "job", "builds")
			if err != nil {
				return err
			}
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			if limit < 1 {
				return apperr.New(apperr.KindUsage, "--limit must be a positive number")
			}
			if offset < 0 {
				return apperr.New(apperr.KindUsage, "--offset must not be negative")
			}
			if limit > 100 {
				env.warn("Warning: Limit capped at 100 to prevent excessive API calls\n")
				limit = 100
			}
			if all {
				limit = 0
			}
			ops, err := env.operations(locator)
			if err != nil {
				return err
			}
			builds, more, err := ops.BuildsPage(cmd.Context(), locator, offset, limit)
			if err != nil {
				return err
			}
			if more {
				env.warn("More results: older builds exist. Next page: --offset %d (or use --all)\n", offset+len(builds))
			}
			env.printBuilds(builds, mode, verbose, urls)
			return nil
		},
	}
	addFormatFlags(cmd, &f, true)
	cmd.Flags().IntVar(&limit, "limit", 5, "Number of builds to show (max 100)")
	cmd.Flags().IntVar(&offset, "offset", 0, "Skip this many of the newest builds")
	cmd.Flags().BoolVar(&all, "all", false, "Fetch every build, ignoring --limit")
	cmd.MarkFlagsMutuallyExclusive("all", "limit")
	cmd.Flags().BoolVar(&urls, "urls", false, "Output only URLs, one per line")
	cmd.MarkFlagsMutuallyExclusive("urls", "json", "xml", "format")
	return cmd
}

func (e *Env) printBuilds(builds []jenkins.BuildSummary, mode string, verbose, urls bool) {
	s := e.outStyle()
	if urls {
		for _, b := range builds {
			e.println(output.CleanLine(b.Links.Self.Href))
		}
		return
	}
	switch {
	case mode == "xml":
		e.println(output.BuildsXML(builds))
		return
	case mode == "json":
		e.println(output.BuildsJSON(builds))
		return
	case len(builds) == 0:
		e.println(s.Yellow("No builds found."))
		return
	}
	e.println(s.Bold("\nRecent Builds:\n"))
	for _, b := range builds {
		label := "UNKNOWN"
		if b.State != nil {
			label = *b.State
		}
		if b.Result != nil && (*b.Result == "SUCCESS" || *b.Result == "FAILURE" || *b.Result == "UNSTABLE") {
			label = *b.Result
		}
		duration := "-"
		if b.DurationInMillis != nil && *b.DurationInMillis != 0 {
			duration = output.FormatDuration(*b.DurationInMillis)
		}
		fmt.Fprintf(e.Stdout, "  %s #%s  %s  %s\n", s.Colored(b.Result, output.StatusIcon(b.Result)), output.CleanLine(b.ID), s.Colored(b.Result, label), duration)
		e.println(s.Gray(fmt.Sprintf("    %s %s", output.IconArrowRight, output.CleanLine(b.Links.Self.Href))))
		if verbose && len(b.ChangeSet) > 0 {
			c := b.ChangeSet[0]
			e.println(s.Gray(fmt.Sprintf("    %s %s", truncate(output.CleanLine(c.CommitID), 7), truncate(output.CleanLine(c.Msg), 50))))
		}
	}
	e.println("")
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

type failuresFlags struct {
	formatFlags
	full, shallow, recursive, smart bool
	tail                            int
	grep                            string
}

func newFailuresCmd(env *Env) *cobra.Command {
	var f failuresFlags
	cmd := &cobra.Command{
		Use:   "failures <build>",
		Short: "Show failed nodes in a build",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			locator, err := env.locator(cmd.Context(), args, "build", "failures")
			if err != nil {
				return err
			}
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			re, err := compileGrep(f.grep)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("tail") && f.tail < 1 {
				return apperr.New(apperr.KindUsage, "--tail must be a positive number")
			}
			ops, err := env.operations(locator)
			if err != nil {
				return err
			}
			console := consoleFilter(f, re)
			failures, err := ops.FailureReport(cmd.Context(), locator, jenkins.FailureOptions{Recursive: !f.shallow, Console: console})
			if err != nil {
				return err
			}
			switch mode {
			case "xml":
				env.println(output.FailuresXML(failures, output.FailuresXMLOptions{Tail: f.tail, Grep: f.grep, Smart: f.smart}))
			case "json":
				env.println(output.FailuresJSON(failures))
			default:
				env.println(output.FailuresText(env.outStyle(), failures, console != nil))
			}
			if len(failures) > 0 {
				return apperr.ErrFailuresFound
			}
			return nil
		},
	}
	addFormatFlags(cmd, &f.formatFlags, true)
	cmd.Flags().BoolVar(&f.full, "full", false, "Include full console output")
	cmd.Flags().BoolVar(&f.shallow, "shallow", false, "Only inspect the given build (no sub-builds)")
	cmd.Flags().BoolVarP(&f.recursive, "recursive", "r", false, "Traverse sub-builds (default)")
	cmd.Flags().IntVar(&f.tail, "tail", 0, "Include the last N console lines")
	cmd.Flags().StringVar(&f.grep, "grep", "", "Keep console lines matching a regex (case-insensitive)")
	cmd.Flags().BoolVar(&f.smart, "smart", false, "Last 100 lines plus all error/fail/exception/fatal lines")
	cmd.MarkFlagsMutuallyExclusive("smart", "grep", "tail")
	return cmd
}

const maxGrepLength = 200

func compileGrep(pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, nil
	}
	if len(pattern) > maxGrepLength {
		return nil, apperr.New(apperr.KindUsage, "Pattern too long (max %d characters)", maxGrepLength)
	}
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return nil, apperr.New(apperr.KindUsage, "Invalid regex pattern: %v", err)
	}
	return re, nil
}

var smartLine = regexp.MustCompile(`(?i)error|fail|exception|fatal`)

const smartTailLines = 100

// consoleLines splits a log into lines. The newline that ends the log does not
// start a new, empty line.
func consoleLines(out string) []string {
	return strings.Split(strings.TrimSuffix(out, "\n"), "\n")
}

func lastN(lines []string, n int) []string {
	if n >= len(lines) {
		return lines
	}
	return lines[len(lines)-n:]
}

func filterConsole(out *string, f failuresFlags, grep *regexp.Regexp) *string {
	if out == nil || *out == "" {
		return out
	}
	lines := consoleLines(*out)
	var kept []string
	switch {
	case f.smart:
		// The last 100 lines as they are, preceded by any earlier lines that
		// look like errors (each distinct line once).
		tail := lastN(lines, smartTailLines)
		seen := map[string]bool{}
		for _, l := range lines[:len(lines)-len(tail)] {
			if smartLine.MatchString(l) && !seen[l] {
				seen[l] = true
				kept = append(kept, l)
			}
		}
		kept = append(kept, tail...)
	case grep != nil:
		for _, l := range lines {
			if grep.MatchString(l) {
				kept = append(kept, l)
			}
		}
	case f.tail > 0:
		kept = lastN(lines, f.tail)
	default:
		return out
	}
	joined := strings.Join(kept, "\n")
	return &joined
}

func newConsoleCmd(env *Env) *cobra.Command {
	var classic, follow bool
	cmd := &cobra.Command{
		Use:   "console <build> [<node-id>] | <node-url>",
		Short: "Get console output for a node or entire build",
		Args:  cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			locator, err := env.locator(cmd.Context(), args, "build or node-url", "console")
			if err != nil {
				return err
			}
			ops, err := env.operations(locator)
			if err != nil {
				return err
			}
			if follow {
				var offset int64
				for {
					chunk, err := ops.ProgressiveConsole(cmd.Context(), locator, offset)
					if err != nil {
						return err
					}
					if chunk.Text != "" {
						fmt.Fprint(env.Stdout, chunk.Text)
					}
					offset = chunk.NextStart
					if !chunk.MoreData {
						break
					}
					select {
					case <-cmd.Context().Done():
						return cmd.Context().Err()
					case <-time.After(time.Second):
					}
				}
				return nil
			}
			if classic {
				if err := ops.StreamBuildConsole(cmd.Context(), locator, env.Stdout); err != nil {
					return err
				}
				return nil
			}
			var info jenkins.PipelineInfo
			var nodeID string
			if len(args) > 1 && args[1] != "" {
				if info, err = jenkins.ParseLocator(locator); err != nil {
					return err
				}
				nodeID = args[1]
			} else if info, nodeID, err = jenkins.ParseNodeURL(locator); err != nil {
				return err
			}
			if err := ops.StreamNodeConsole(cmd.Context(), info, nodeID, env.Stdout); err != nil {
				return err
			}
			env.println("")
			return nil
		},
	}
	cmd.Flags().BoolVar(&classic, "classic", false, "Fetch full classic /consoleText for the build (no node-id required)")
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Stream live build output via /logText/progressiveText until finished")
	return cmd
}

func newSchemaCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "Output JSON Schema for each command's --json output",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			env.println(strings.TrimRight(string(schemaJSON), "\n"))
			return nil
		},
	}
}
