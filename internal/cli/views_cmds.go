package cli

import (
	"fmt"

	"github.com/aaronshaf/jk/internal/output"
	"github.com/spf13/cobra"
)

func newViewsCmd(env *Env) *cobra.Command {
	var f formatFlags
	var pg pageFlags
	var createName, deleteName, addJob, removeJob, configName, setConfigName, xmlInline, xmlFile string
	cmd := &cobra.Command{
		Use:   "views [name]",
		Short: "List, inspect, read/write config.xml, create, update, or delete Jenkins views",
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
			if configName != "" {
				xmlBody, err := ops.ViewConfigXML(cmd.Context(), configName)
				if err != nil {
					return err
				}
				fmt.Fprint(env.Stdout, xmlBody)
				return nil
			}
			if setConfigName != "" {
				xmlBody, err := readXMLSource(xmlInline, xmlFile)
				if err != nil {
					return err
				}
				if err := ops.UpdateViewConfigXML(cmd.Context(), setConfigName, xmlBody); err != nil {
					return err
				}
				return printActionOK(env, mode, "view-set-config", "Updated config.xml for view "+setConfigName)
			}
			if createName != "" {
				if err := ops.CreateView(cmd.Context(), createName); err != nil {
					return err
				}
				return printActionOK(env, mode, "view-create", "Created view "+createName)
			}
			if deleteName != "" {
				if err := ops.DeleteView(cmd.Context(), deleteName); err != nil {
					return err
				}
				return printActionOK(env, mode, "view-delete", "Deleted view "+deleteName)
			}
			if len(args) > 0 {
				viewName := args[0]
				if addJob != "" {
					if err := ops.AddJobToView(cmd.Context(), viewName, addJob); err != nil {
						return err
					}
					return printActionOK(env, mode, "view-add-job", fmt.Sprintf("Added %s to view %s", addJob, viewName))
				}
				if removeJob != "" {
					if err := ops.RemoveJobFromView(cmd.Context(), viewName, removeJob); err != nil {
						return err
					}
					return printActionOK(env, mode, "view-remove-job", fmt.Sprintf("Removed %s from view %s", removeJob, viewName))
				}
				detail, err := ops.ViewDetail(cmd.Context(), viewName)
				if err != nil {
					return err
				}
				detail.Jobs = paginate(env, detail.Jobs, pg)
				return printStructured(env, mode, "view", "job", detail, func() {
					fmt.Fprintf(env.Stdout, "%s (%d jobs)\n", output.CleanLine(detail.Name), len(detail.Jobs))
					for _, j := range detail.Jobs {
						fmt.Fprintf(env.Stdout, "  %s\n", output.CleanLine(j.Name))
					}
				})
			}
			views, err := ops.Views(cmd.Context())
			if err != nil {
				return err
			}
			views = paginate(env, views, pg)
			return printStructured(env, mode, "views", "view", views, func() {
				for _, v := range views {
					fmt.Fprintf(env.Stdout, "  %-20s %s\n", output.CleanLine(v.Name), v.URL)
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	addPageFlags(cmd, &pg, "views")
	cmd.Flags().StringVar(&createName, "create", "", "Create a new ListView")
	cmd.Flags().StringVar(&deleteName, "delete", "", "Delete a view")
	cmd.Flags().StringVar(&addJob, "add-job", "", "Add a job name to <name> view")
	cmd.Flags().StringVar(&removeJob, "remove-job", "", "Remove a job name from <name> view")
	cmd.Flags().StringVar(&configName, "config", "", "Fetch config.xml for a view")
	cmd.Flags().StringVar(&setConfigName, "set-config", "", "Update config.xml for a view (with --xml-data/--xml-file)")
	cmd.Flags().StringVar(&xmlInline, "xml-data", "", "Inline XML payload (for --set-config)")
	cmd.Flags().StringVar(&xmlFile, "xml-file", "", "Path to XML file (for --set-config)")
	return cmd
}
