package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/jenkins"
	"github.com/aaronshaf/jk/internal/output"
	"github.com/spf13/cobra"
)

func newPluginsCmd(env *Env) *cobra.Command {
	var f formatFlags
	var pg pageFlags
	var updatesOnly bool
	var installSpec string
	cmd := &cobra.Command{
		Use:   "plugins",
		Short: "List installed Jenkins plugins or install a plugin",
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
			if installSpec != "" {
				shortName, ver, _ := strings.Cut(installSpec, "@")
				if err := ops.InstallPlugin(cmd.Context(), shortName, ver); err != nil {
					return err
				}
				return printActionOK(env, mode, "plugin-install", "Scheduled plugin install: "+installSpec)
			}
			plugins, err := ops.Plugins(cmd.Context())
			if err != nil {
				return err
			}
			if updatesOnly {
				filtered := make([]jenkins.PluginInfo, 0)
				for _, p := range plugins {
					if p.HasUpdate {
						filtered = append(filtered, p)
					}
				}
				plugins = filtered
			}
			plugins = paginate(env, plugins, pg)
			return printStructured(env, mode, "plugins", "plugin", plugins, func() {
				for _, p := range plugins {
					upd := ""
					if p.HasUpdate {
						upd = " [update available]"
					}
					fmt.Fprintf(env.Stdout, "  %-32s %s%s\n", output.CleanLine(p.ShortName), output.CleanLine(p.Version), upd)
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	addPageFlags(cmd, &pg, "plugins")
	cmd.Flags().BoolVar(&updatesOnly, "updates", false, "Only show plugins with available updates")
	cmd.Flags().StringVar(&installSpec, "install", "", "Install plugin (shortName or shortName@version)")
	return cmd
}

func newServerCmd(env *Env) *cobra.Command {
	var f formatFlags
	cmd := &cobra.Command{
		Use:   "server",
		Short: "Show Jenkins controller version and status",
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
			info, err := ops.ServerInfo(cmd.Context())
			if err != nil {
				return err
			}
			switch mode {
			case "json":
				env.println(output.JSON(info))
			case "xml":
				env.println(output.GenericXML("server", "item", info))
			default:
				fmt.Fprintf(env.Stdout, "Jenkins %s (mode=%s, executors=%d, quiet=%v)\n",
					info.Version, info.Mode, info.NumExecutors, info.QuietingDown)
			}
			return nil
		},
	}
	addFormatFlags(cmd, &f, true)
	return cmd
}

func newUsersCmd(env *Env) *cobra.Command {
	var f formatFlags
	var pg pageFlags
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
			users = paginate(env, users, pg)
			return printStructured(env, mode, "users", "user", users, func() {
				for _, u := range users {
					fmt.Fprintf(env.Stdout, "  %-20s %s\n", output.CleanLine(u.ID), output.CleanLine(u.FullName))
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	addPageFlags(cmd, &pg, "users")
	cmd.Flags().BoolVar(&me, "me", false, "Show the authenticated user (/me/api/json)")
	return cmd
}

func newCredentialsCmd(env *Env) *cobra.Command {
	var f formatFlags
	var pg pageFlags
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
				doms = paginate(env, doms, pg)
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
			creds = paginate(env, creds, pg)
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
	addPageFlags(cmd, &pg, "credentials")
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

func newFingerprintCmd(env *Env) *cobra.Command {
	var f formatFlags
	cmd := &cobra.Command{
		Use:   "fingerprint <md5>",
		Short: "Inspect a Jenkins artifact fingerprint by MD5 hash",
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
			fp, err := ops.Fingerprint(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return printStructured(env, mode, "fingerprint", "item", fp, func() {
				fmt.Fprintf(env.Stdout, "%s (%s)\n", output.CleanLine(fp.FileName), fp.Hash)
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	return cmd
}

func newScriptCmd(env *Env) *cobra.Command {
	var filePath string
	cmd := &cobra.Command{
		Use:   "script [groovy]",
		Short: "Run a Groovy script on the Jenkins controller (/scriptText, admin only)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var src string
			if filePath != "" {
				b, err := os.ReadFile(filePath)
				if err != nil {
					return apperr.Wrap(apperr.KindUsage, err, "Cannot read script file: %v", err)
				}
				src = string(b)
			} else if len(args) > 0 {
				src = args[0]
			} else {
				var err error
				src, err = env.stdinText(cmd.Context())
				if err != nil {
					return err
				}
			}
			ops, err := env.operations()
			if err != nil {
				return err
			}
			out, err := ops.ScriptConsole(cmd.Context(), src)
			if err != nil {
				return err
			}
			fmt.Fprint(env.Stdout, out)
			if out != "" && !strings.HasSuffix(out, "\n") {
				env.println("")
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&filePath, "file", "f", "", "Read Groovy script from file")
	return cmd
}
