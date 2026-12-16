package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/aaronshaf/jk/internal/apperr"
)

// Version is set at build time with -ldflags "-X github.com/aaronshaf/jk/internal/cli.Version=...".
var Version = ""

var readBuildInfo = debug.ReadBuildInfo

func version() string {
	if Version != "" {
		return Version
	}
	if bi, ok := readBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

var helpMarker = regexp.MustCompile(`«([bcg]):([^»]*)»`)

// RenderHelp expands help markers into styled text.
func (e *Env) renderHelp(text string, color bool) string {
	s := e.outStyle()
	s.Enabled = s.Enabled && color
	return helpMarker.ReplaceAllStringFunc(text, func(m string) string {
		sub := helpMarker.FindStringSubmatch(m)
		switch sub[1] {
		case "b":
			return s.Bold(sub[2])
		case "c":
			return s.Cyan(sub[2])
		}
		return s.Gray(sub[2])
	})
}

func (e *Env) showHelp(name string) {
	text, ok := helpTexts[name]
	if !ok {
		text = helpTexts["general"]
	}
	fmt.Fprintln(e.Stdout, e.renderHelp(text, true))
}

// Execute runs jk and returns the process exit code.
func Execute(ctx context.Context, args []string, env *Env) int {
	env.Version = version()
	out := &errWriter{w: env.Stdout}
	env.Stdout = out
	root := newRoot(env)
	root.SetArgs(args)
	root.SetOut(env.Stdout)
	root.SetErr(env.Stderr)

	cmd, err := root.ExecuteContextC(ctx)
	if err == nil {
		if out.err != nil && !errors.Is(out.err, syscall.EPIPE) {
			fmt.Fprintf(env.Stderr, "Error: could not write output: %v\n", out.err)
			return apperr.ExitIO
		}
		return apperr.ExitOK
	}
	verbose, _ := root.PersistentFlags().GetBool("verbose")
	if _, ok := apperr.As(err); !ok && !errors.Is(err, apperr.ErrFailuresFound) && !errors.Is(err, context.Canceled) {
		// Cobra's own parsing errors (unknown flag, bad value, wrong arg count).
		err = apperr.New(apperr.KindUsage, "%s", strings.TrimPrefix(err.Error(), "Error: "))
	}
	env.reportError(cmd, err, verbose)
	if errors.Is(err, context.Canceled) {
		return apperr.ExitInterrupted
	}
	return apperr.ExitCode(err)
}

func newRoot(env *Env) *cobra.Command {
	root := &cobra.Command{
		Use:           "jk",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       env.Version,
		RunE: func(cmd *cobra.Command, args []string) error {
			env.showHelp("general")
			return nil
		},
	}
	// The generated completion commands capture the output writer when they are
	// created, so it has to be set before they are.
	root.SetOut(env.Stdout)
	root.SetErr(env.Stderr)
	root.SetVersionTemplate("jk {{.Version}}\n")
	root.CompletionOptions.HiddenDefaultCmd = false
	root.PersistentFlags().BoolP("verbose", "v", false, "Show detailed error information")
	root.PersistentFlags().StringVar(&env.Profile, "profile", env.Profile, "Named profile from ~/.config/jk/config.json (or JK_PROFILE)")

	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		switch {
		case cmd == root:
			env.showHelp("general")
		case cmd.HasParent() && cmd.Parent().Name() == "completion":
			env.showHelp("completion")
		default:
			env.showHelp(cmd.Name())
		}
	})

	root.AddCommand(
		newSetupCmd(env),
		newBuildCmd(env),
		newBuildsCmd(env),
		newFailuresCmd(env),
		newConsoleCmd(env),
		newWatchCmd(env),
		newStopCmd(env),
		newRetriggerCmd(env),
		newJobsCmd(env),
		newJobCmd(env),
		newFolderCmd(env),
		newRunsCmd(env),
		newChangesCmd(env),
		newFingerprintCmd(env),
		newScriptCmd(env),
		newTriggerCmd(env),
		newQueueCmd(env),
		newTestsCmd(env),
		newArtifactsCmd(env),
		newStagesCmd(env),
		newInputCmd(env),
		newAgentsCmd(env),
		newLabelCmd(env),
		newViewsCmd(env),
		newUsersCmd(env),
		newPluginsCmd(env),
		newCredentialsCmd(env),
		newSystemCmd(env),
		newServerCmd(env),
		newAPICmd(env),
		newProfilesCmd(env),
		newMCPCmd(env),
		newSchemaCmd(env),
		newDoctorCmd(env),
		newHelpCmd(env),
	)

	// Arguments are locators, not file names.
	for _, c := range root.Commands() {
		if c.ValidArgsFunction == nil {
			c.ValidArgsFunction = func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
		}
	}

	root.InitDefaultCompletionCmd()
	if c, _, err := root.Find([]string{"completion"}); err == nil && c != root {
		c.Args = cobra.ArbitraryArgs
		c.RunE = func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return apperr.New(apperr.KindUsage, "unknown shell %q; use bash, zsh, fish or powershell", args[0])
			}
			env.showHelp("completion")
			return nil
		}
	}
	return root
}

func newHelpCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "help [command]",
		Short: "Show help for a command",
		Args:  cobra.MaximumNArgs(1),
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			var names []string
			for n := range helpTexts {
				if n != "general" {
					names = append(names, n)
				}
			}
			sort.Strings(names)
			return names, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			name := "general"
			if len(args) > 0 {
				name = args[0]
				if _, ok := helpTexts[name]; !ok {
					return apperr.New(apperr.KindUsage, "unknown command %q; run 'jk help' for the list", name)
				}
			}
			env.showHelp(name)
			return nil
		},
	}
}

// errWriter remembers the first write error so a closed or full stdout is not
// reported as success.
type errWriter struct {
	w   io.Writer
	err error
}

func (e *errWriter) Write(p []byte) (int, error) {
	n, err := e.w.Write(p)
	if err != nil && e.err == nil {
		e.err = err
	}
	return n, err
}

// Fd lets terminal detection see through the wrapper.
func (e *errWriter) Fd() uintptr {
	if f, ok := e.w.(interface{ Fd() uintptr }); ok {
		return f.Fd()
	}
	return ^uintptr(0)
}
