package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/output"
)

func newStopCmd(env *Env) *cobra.Command {
	var f formatFlags
	cmd := &cobra.Command{
		Use:   "stop <build>",
		Short: "Stop a running build",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return env.action(cmd, args, "stop", f, func(ctx context.Context, locator string) (string, error) {
				ops, err := env.operations(locator)
				if err != nil {
					return "", err
				}
				return "Build stopped", ops.Stop(ctx, locator)
			})
		},
	}
	addFormatFlags(cmd, &f, false)
	return cmd
}

func newRetriggerCmd(env *Env) *cobra.Command {
	var f formatFlags
	var stage string
	cmd := &cobra.Command{
		Use:   "retrigger <build>",
		Short: "Replay a build, or restart from a stage",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return env.action(cmd, args, "retrigger", f, func(ctx context.Context, locator string) (string, error) {
				ops, err := env.operations(locator)
				if err != nil {
					return "", err
				}
				return "Retrigger queued", ops.Retrigger(ctx, locator, stage)
			})
		},
	}
	addFormatFlags(cmd, &f, false)
	cmd.Flags().StringVar(&stage, "stage", "", "Restart from a named stage (Declarative Pipelines only)")
	return cmd
}

// action runs a write command. Failures are rendered in the requested format
// on stderr, then returned so the exit code reflects the error kind.
func (e *Env) action(cmd *cobra.Command, args []string, name string, f formatFlags, do func(context.Context, string) (string, error)) error {
	verbose, _ := cmd.Flags().GetBool("verbose")
	locator, err := e.locator(cmd.Context(), args, "build", name)
	if err != nil {
		return err
	}
	mode, err := f.resolve()
	if err != nil {
		return err
	}
	okMsg, err := do(cmd.Context(), locator)
	if err != nil {
		if mode == "human" || errors.Is(err, context.Canceled) {
			return err
		}
		e.printActionError(name, mode, verbose, err)
		return &reported{err}
	}
	switch mode {
	case "xml":
		e.println(output.ActionXML(output.ActionResult{Status: "ok", Action: name}))
	case "json":
		e.println(output.JSON(output.ActionResult{Status: "ok", Action: name}))
	default:
		e.println(e.outStyle().Green("✓ " + okMsg))
	}
	return nil
}

func (e *Env) printActionError(name, mode string, verbose bool, err error) {
	r := output.ActionResult{Status: "error", Action: name, Message: err.Error()}
	if ae, ok := apperr.As(err); ok && verbose {
		r.URL = ae.URL
		if ae.Err != nil {
			r.Cause = fmt.Sprint(ae.Err)
		}
	}
	if mode == "xml" {
		fmt.Fprintln(e.Stderr, output.ActionXML(r))
		return
	}
	fmt.Fprintln(e.Stderr, output.JSON(r))
}

// reported wraps an error that was already printed in a machine format.
type reported struct{ error }

func (r *reported) Unwrap() error { return r.error }
