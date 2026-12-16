package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/output"
)

func newUsersCmd(env *Env) *cobra.Command {
	var f formatFlags
	var me bool
	cmd := &cobra.Command{
		Use:   "users [user-id]",
		Short: "Inspect current user (--me), a specific user, or list all known users",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			ops, err := env.operations()
			if err != nil {
				return err
			}
			if me {
				u, err := ops.CurrentUser(cmd.Context())
				if err != nil {
					return err
				}
				return printStructured(env, mode, "user", "item", u, func() {
					fmt.Fprintf(env.Stdout, "%s (%s)\n", output.CleanLine(u.FullName), output.CleanLine(u.ID))
				})
			}
			if len(args) > 0 {
				u, err := ops.UserDetail(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				return printStructured(env, mode, "user", "item", u, func() {
					fmt.Fprintf(env.Stdout, "%s (%s) %s\n", output.CleanLine(u.FullName), output.CleanLine(u.ID), u.AbsoluteURL)
				})
			}
			users, err := ops.People(cmd.Context())
			if err != nil {
				return err
			}
			return printStructured(env, mode, "users", "user", users, func() {
				for _, u := range users {
					fmt.Fprintf(env.Stdout, "  %-20s %s\n", output.CleanLine(u.ID), output.CleanLine(u.FullName))
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	cmd.Flags().BoolVar(&me, "me", false, "Show the authenticated user (/me/api/json)")
	return cmd
}

func newLabelCmd(env *Env) *cobra.Command {
	var f formatFlags
	cmd := &cobra.Command{
		Use:   "label <name>",
		Short: "Inspect an agent label's executors, nodes, and tied jobs",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			ops, err := env.operations()
			if err != nil {
				return err
			}
			detail, err := ops.LabelDetail(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return printStructured(env, mode, "label", "item", detail, func() {
				fmt.Fprintf(env.Stdout, "%s (executors=%d, busy=%d, idle=%d, offline=%v)\n",
					output.CleanLine(detail.Name), detail.TotalExecutors, detail.BusyExecutors, detail.IdleExecutors, detail.Offline)
				for _, n := range detail.Nodes {
					fmt.Fprintf(env.Stdout, "  node: %s\n", output.CleanLine(n))
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	return cmd
}

func newCredentialsCmd(env *Env) *cobra.Command {
	var f formatFlags
	var domains bool
	cmd := &cobra.Command{
		Use:   "credentials",
		Short: "List system credential metadata or domains (never exposes secret values)",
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
			if domains {
				doms, err := ops.CredentialDomains(cmd.Context())
				if err != nil {
					return err
				}
				return printStructured(env, mode, "domains", "domain", doms, func() {
					for _, d := range doms {
						fmt.Fprintf(env.Stdout, "  %-16s %s\n", output.CleanLine(d.URLName), output.CleanLine(d.DisplayName))
					}
				})
			}
			creds, err := ops.Credentials(cmd.Context())
			if err != nil {
				return err
			}
			return printStructured(env, mode, "credentials", "credential", creds, func() {
				if len(creds) == 0 {
					env.println(env.outStyle().Yellow("No system credentials found."))
					return
				}
				for _, c := range creds {
					fmt.Fprintf(env.Stdout, "  %-24s %-24s %s\n", output.CleanLine(c.ID), output.CleanLine(c.TypeName), output.CleanLine(c.Description))
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	cmd.Flags().BoolVar(&domains, "domains", false, "List credential domains under the system store")
	return cmd
}

func newSystemCmd(env *Env) *cobra.Command {
	var f formatFlags
	var load, quietDown, cancelQuiet, safeRestart, restart, reload bool
	var reason string
	cmd := &cobra.Command{
		Use:   "system",
		Short: "Inspect overall load or manage quiet-down / restart / reload",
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
			switch {
			case quietDown:
				if err := ops.QuietDown(cmd.Context(), reason); err != nil {
					return err
				}
				return printActionOK(env, mode, "quiet-down", "Jenkins entered quiet-down mode")
			case cancelQuiet:
				if err := ops.CancelQuietDown(cmd.Context()); err != nil {
					return err
				}
				return printActionOK(env, mode, "cancel-quiet-down", "Jenkins exited quiet-down mode")
			case safeRestart:
				if err := ops.SafeRestart(cmd.Context()); err != nil {
					return err
				}
				return printActionOK(env, mode, "safe-restart", "Jenkins safe restart scheduled")
			case restart:
				if err := ops.Restart(cmd.Context()); err != nil {
					return err
				}
				return printActionOK(env, mode, "restart", "Jenkins immediate restart triggered")
			case reload:
				if err := ops.ReloadConfig(cmd.Context()); err != nil {
					return err
				}
				return printActionOK(env, mode, "reload", "Jenkins configuration reloaded from disk")
			default:
				stats, err := ops.OverallLoad(cmd.Context())
				if err != nil {
					return err
				}
				return printStructured(env, mode, "overallLoad", "item", stats, func() {
					env.println(output.JSON(stats))
				})
			}
		},
	}
	addFormatFlags(cmd, &f, true)
	cmd.Flags().BoolVar(&load, "load", false, "Show /overallLoad/api/json metrics (default)")
	cmd.Flags().BoolVar(&quietDown, "quiet-down", false, "Put Jenkins into quiet-down mode")
	cmd.Flags().StringVar(&reason, "reason", "", "Reason for --quiet-down")
	cmd.Flags().BoolVar(&cancelQuiet, "cancel-quiet-down", false, "Cancel quiet-down mode")
	cmd.Flags().BoolVar(&safeRestart, "safe-restart", false, "Schedule a safe restart")
	cmd.Flags().BoolVar(&restart, "restart", false, "Trigger an immediate restart")
	cmd.Flags().BoolVar(&reload, "reload", false, "Reload Jenkins configuration from disk (POST /reload)")
	cmd.MarkFlagsMutuallyExclusive("load", "quiet-down", "cancel-quiet-down", "safe-restart", "restart", "reload")
	return cmd
}

func printStructured(env *Env, mode, rootTag, itemTag string, v any, human func()) error {
	switch mode {
	case "json":
		env.println(output.JSON(v))
	case "xml":
		env.println(output.GenericXML(rootTag, itemTag, v))
	default:
		human()
	}
	return nil
}

func printActionOK(env *Env, mode, action, msg string) error {
	switch mode {
	case "json":
		env.println(output.JSON(output.ActionResult{Status: "ok", Action: action}))
	case "xml":
		env.println(output.ActionXML(output.ActionResult{Status: "ok", Action: action}))
	default:
		env.println(env.outStyle().Green("✓ " + msg))
	}
	return nil
}

func readXMLSource(inline, filePath string) (string, error) {
	if strings.TrimSpace(filePath) != "" {
		b, err := os.ReadFile(filePath)
		if err != nil {
			return "", apperr.Wrap(apperr.KindUsage, err, "Cannot read XML file %q: %v", filePath, err)
		}
		return string(b), nil
	}
	return inline, nil
}
