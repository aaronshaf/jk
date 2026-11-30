package cli

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aaronshaf/jk/internal/apperr"
)

// Version is set at build time with -ldflags "-X github.com/aaronshaf/jk/internal/cli.Version=...".
var Version = ""

func version() string {
	if Version != "" {
		return Version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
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
	root := newRoot(env)
	root.SetArgs(args)
	root.SetOut(env.Stdout)
	root.SetErr(env.Stderr)

	err := root.ExecuteContext(ctx)
	if err == nil {
		return apperr.ExitOK
	}
	var already *reported
	if errors.As(err, &already) {
		return apperr.ExitCode(already.error)
	}
	verbose, _ := root.PersistentFlags().GetBool("verbose")
	if _, ok := apperr.As(err); !ok && !errors.Is(err, apperr.ErrFailuresFound) && !errors.Is(err, context.Canceled) {
		// Cobra's own parsing errors (unknown flag, bad value, wrong arg count).
		err = apperr.New(apperr.KindUsage, "%s", strings.TrimPrefix(err.Error(), "Error: "))
	}
	env.reportError(err, verbose)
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
	root.SetVersionTemplate("jk {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().BoolP("verbose", "v", false, "Show detailed error information")

	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		if cmd == root {
			env.showHelp("general")
			return
		}
		env.showHelp(cmd.Name())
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
		newSchemaCmd(env),
		newHelpCmd(env),
	)
	return root
}

func newHelpCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "help [command]",
		Short: "Show help for a command",
		Args:  cobra.MaximumNArgs(1),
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
