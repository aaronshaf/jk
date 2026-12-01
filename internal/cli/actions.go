package cli

import (
	"context"

	"github.com/spf13/cobra"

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

// action runs a write command. Failures are returned and Execute renders them
// in the requested format.
func (e *Env) action(cmd *cobra.Command, args []string, name string, f formatFlags, do func(context.Context, string) (string, error)) error {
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
		return err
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
