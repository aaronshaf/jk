package cli

import (
	"fmt"
	"strconv"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/output"
	"github.com/spf13/cobra"
)

func newQueueCmd(env *Env) *cobra.Command {
	var f formatFlags
	var pg pageFlags
	cmd := &cobra.Command{
		Use:   "queue",
		Short: "Inspect or cancel items in the Jenkins build queue",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			ops, err := env.operations()
			if err != nil {
				return err
			}
			items, err := ops.Queue(cmd.Context())
			if err != nil {
				return err
			}
			items = paginate(env, items, pg)
			switch mode {
			case "json":
				env.println(output.JSON(items))
			case "xml":
				env.println(output.GenericXML("queue", "item", items))
			default:
				if len(items) == 0 {
					env.println(env.outStyle().Yellow("Build queue is empty."))
					return nil
				}
				for _, it := range items {
					fmt.Fprintf(env.Stdout, "  #%-6d %s  %s\n", it.ID, output.CleanLine(it.Task.Name), output.CleanLine(it.Why))
				}
			}
			return nil
		},
	}
	addFormatFlags(cmd, &f, true)
	addPageFlags(cmd, &pg, "queue items")

	var cf formatFlags
	cancelCmd := &cobra.Command{
		Use:   "cancel <queue-id>",
		Short: "Cancel a queued build item",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := cf.resolve()
			if err != nil {
				return err
			}
			id, err := strconv.Atoi(args[0])
			if err != nil || id <= 0 {
				return apperr.New(apperr.KindUsage, "Invalid queue ID %q: expected positive integer", args[0])
			}
			ops, err := env.operations()
			if err != nil {
				return err
			}
			if err := ops.CancelQueueItem(cmd.Context(), id); err != nil {
				return err
			}
			switch mode {
			case "json":
				env.println(output.JSON(output.ActionResult{Status: "ok", Action: "queue-cancel"}))
			case "xml":
				env.println(output.ActionXML(output.ActionResult{Status: "ok", Action: "queue-cancel"}))
			default:
				env.println(env.outStyle().Green(fmt.Sprintf("✓ Cancelled queue item #%d", id)))
			}
			return nil
		},
	}
	addFormatFlags(cancelCmd, &cf, false)
	cmd.AddCommand(cancelCmd)
	return cmd
}
