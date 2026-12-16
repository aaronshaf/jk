package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/aaronshaf/jk/internal/config"
	"github.com/aaronshaf/jk/internal/output"
)

func newProfilesCmd(env *Env) *cobra.Command {
	var f formatFlags
	cmd := &cobra.Command{
		Use:   "profiles",
		Short: "Manage named Jenkins server profiles",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProfilesList(env, f)
		},
	}
	addFormatFlags(cmd, &f, true)

	var lf formatFlags
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List configured profiles",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProfilesList(env, lf)
		},
	}
	addFormatFlags(listCmd, &lf, true)

	var uf formatFlags
	useCmd := &cobra.Command{
		Use:   "use <name>",
		Short: "Set the default profile",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := uf.resolve()
			if err != nil {
				return err
			}
			if err := config.UseProfile(args[0]); err != nil {
				return err
			}
			switch mode {
			case "json":
				env.println(output.JSON(output.ActionResult{Status: "ok", Action: "profile-use"}))
			case "xml":
				env.println(output.ActionXML(output.ActionResult{Status: "ok", Action: "profile-use"}))
			default:
				env.println(env.outStyle().Green("✓ Default profile set to " + args[0]))
			}
			return nil
		},
	}
	addFormatFlags(useCmd, &uf, false)

	var df formatFlags
	delCmd := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a named profile",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := df.resolve()
			if err != nil {
				return err
			}
			if err := config.DeleteProfile(args[0]); err != nil {
				return err
			}
			switch mode {
			case "json":
				env.println(output.JSON(output.ActionResult{Status: "ok", Action: "profile-delete"}))
			case "xml":
				env.println(output.ActionXML(output.ActionResult{Status: "ok", Action: "profile-delete"}))
			default:
				env.println(env.outStyle().Green("✓ Deleted profile " + args[0]))
			}
			return nil
		},
	}
	addFormatFlags(delCmd, &df, false)

	cmd.AddCommand(listCmd, useCmd, delCmd)
	return cmd
}

func runProfilesList(env *Env, f formatFlags) error {
	mode, err := f.resolve()
	if err != nil {
		return err
	}
	profiles, err := config.ListProfiles(env.Stderr)
	if err != nil {
		return err
	}
	switch mode {
	case "json":
		env.println(output.JSON(profiles))
	case "xml":
		env.println(output.GenericXML("profiles", "profile", profiles))
	default:
		if len(profiles) == 0 {
			env.println(env.outStyle().Yellow("No named profiles configured."))
			return nil
		}
		for _, p := range profiles {
			star := " "
			if p.Default {
				star = "*"
			}
			fmt.Fprintf(env.Stdout, " %s %-16s %s (%s)\n", star, output.CleanLine(p.Name), output.CleanLine(p.JenkinsURL), p.AuthType)
		}
	}
	return nil
}
