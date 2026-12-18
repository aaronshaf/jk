package cli

import (
	"fmt"

	"github.com/aaronshaf/jk/internal/output"
	"github.com/spf13/cobra"
)

func newAgentsCmd(env *Env) *cobra.Command {
	var f formatFlags
	var pg pageFlags
	var toggleName, message, detailName, configName, setConfigName, logName, launchName, deleteName, xmlInline, xmlFile string
	cmd := &cobra.Command{
		Use:   "agents",
		Short: "List/inspect Jenkins agents, read/write config.xml, read log, toggle offline, launch, or delete",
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
			case detailName != "":
				ag, err := ops.AgentDetail(cmd.Context(), detailName)
				if err != nil {
					return err
				}
				return printStructured(env, mode, "agent", "item", ag, func() {
					fmt.Fprintf(env.Stdout, "%s (offline=%v, executors=%d, idle=%v)\n",
						output.CleanLine(ag.DisplayName), ag.Offline, ag.NumExecutors, ag.Idle)
				})
			case configName != "":
				xmlBody, err := ops.AgentConfigXML(cmd.Context(), configName)
				if err != nil {
					return err
				}
				fmt.Fprint(env.Stdout, xmlBody)
				return nil
			case setConfigName != "":
				xmlBody, err := readXMLSource(xmlInline, xmlFile)
				if err != nil {
					return err
				}
				if err := ops.UpdateAgentConfigXML(cmd.Context(), setConfigName, xmlBody); err != nil {
					return err
				}
				return printActionOK(env, mode, "agent-set-config", "Updated config.xml for "+setConfigName)
			case logName != "":
				logText, err := ops.AgentLog(cmd.Context(), logName)
				if err != nil {
					return err
				}
				fmt.Fprint(env.Stdout, logText)
				return nil
			case launchName != "":
				if err := ops.LaunchAgent(cmd.Context(), launchName); err != nil {
					return err
				}
				return printActionOK(env, mode, "agent-launch", "Triggered launch for "+launchName)
			case deleteName != "":
				if err := ops.DeleteAgent(cmd.Context(), deleteName); err != nil {
					return err
				}
				return printActionOK(env, mode, "agent-delete", "Deleted agent "+deleteName)
			case toggleName != "":
				if err := ops.ToggleAgentOffline(cmd.Context(), toggleName, message); err != nil {
					return err
				}
				return printActionOK(env, mode, "agent-toggle-offline", "Toggled offline state for "+toggleName)
			}
			agents, err := ops.Agents(cmd.Context())
			if err != nil {
				return err
			}
			agents = paginate(env, agents, pg)
			return printStructured(env, mode, "agents", "agent", agents, func() {
				for _, a := range agents {
					state := "online"
					if a.Offline {
						state = "offline"
					}
					fmt.Fprintf(env.Stdout, "  %-24s %-8s executors=%d idle=%v\n", output.CleanLine(a.DisplayName), state, a.NumExecutors, a.Idle)
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	addPageFlags(cmd, &pg, "agents")
	cmd.Flags().StringVar(&detailName, "detail", "", "Inspect a single agent node")
	cmd.Flags().StringVar(&configName, "config", "", "Fetch config.xml for an agent node")
	cmd.Flags().StringVar(&setConfigName, "set-config", "", "Update config.xml for an agent node (with --xml-data/--xml-file)")
	cmd.Flags().StringVar(&logName, "log", "", "Fetch connection log for an agent node")
	cmd.Flags().StringVar(&xmlInline, "xml-data", "", "Inline XML payload (for --set-config)")
	cmd.Flags().StringVar(&xmlFile, "xml-file", "", "Path to XML file (for --set-config)")
	cmd.Flags().StringVar(&launchName, "launch", "", "Launch/reconnect an agent node")
	cmd.Flags().StringVar(&deleteName, "delete", "", "Delete an agent node")
	cmd.Flags().StringVar(&toggleName, "toggle-offline", "", "Toggle temporary offline state for the named agent")
	cmd.Flags().StringVar(&message, "message", "", "Offline reason message (with --toggle-offline)")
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
