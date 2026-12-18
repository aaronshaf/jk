package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/output"
	"github.com/spf13/cobra"
)

func newJobsCmd(env *Env) *cobra.Command {
	var f formatFlags
	var pg pageFlags
	cmd := &cobra.Command{
		Use:   "jobs [folder]",
		Short: "List jobs and folders",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			folder := ""
			if len(args) > 0 {
				folder = args[0]
			}
			ops, err := env.operations(folder)
			if err != nil {
				return err
			}
			jobs, more, err := ops.JobsPage(cmd.Context(), folder, pg.offset, pg.limit)
			if err != nil {
				return err
			}
			if more {
				env.warn("More results: showing %d-%d. Next page: --offset %d\n", pg.offset+1, pg.offset+len(jobs), pg.offset+len(jobs))
			}
			switch mode {
			case "json":
				env.println(output.JSON(jobs))
			case "xml":
				env.println(output.GenericXML("jobs", "job", jobs))
			default:
				if len(jobs) == 0 {
					env.println(env.outStyle().Yellow("No jobs found."))
					return nil
				}
				for _, j := range jobs {
					name := j.FullName
					if name == "" {
						name = j.Name
					}
					color := j.Color
					if color == "" {
						color = "folder"
					}
					fmt.Fprintf(env.Stdout, "  %-10s %s\n", color, output.CleanLine(name))
				}
			}
			return nil
		},
	}
	addFormatFlags(cmd, &f, true)
	addPageFlags(cmd, &pg, "jobs")
	return cmd
}

func newJobCmd(env *Env) *cobra.Command {
	var f formatFlags
	var showConfig, enable, disable, delJob, wipeWS, scanJob bool
	var createName, folderLoc, copyFrom, renameTo, xmlInline, xmlFile, setDesc, lastAlias string
	cmd := &cobra.Command{
		Use:   "job [<job>]",
		Short: "Inspect a job, read/write config.xml, create/copy/rename/delete, or enable/disable",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			if createName != "" {
				ops, err := env.operations(folderLoc)
				if err != nil {
					return err
				}
				if copyFrom != "" {
					if err := ops.CopyJob(cmd.Context(), folderLoc, createName, copyFrom); err != nil {
						return err
					}
					return printActionOK(env, mode, "job-copy", "Copied job "+copyFrom+" to "+createName)
				}
				xmlBody, err := readXMLSource(xmlInline, xmlFile)
				if err != nil {
					return err
				}
				if err := ops.CreateJob(cmd.Context(), folderLoc, createName, xmlBody); err != nil {
					return err
				}
				return printActionOK(env, mode, "job-create", "Created job "+createName)
			}
			locator, err := env.locator(cmd.Context(), args, "job", "job")
			if err != nil {
				return err
			}
			ops, err := env.operations(locator)
			if err != nil {
				return err
			}
			if showConfig {
				xmlBody, err := ops.JobConfigXML(cmd.Context(), locator)
				if err != nil {
					return err
				}
				fmt.Fprint(env.Stdout, xmlBody)
				if !strings.HasSuffix(xmlBody, "\n") {
					env.println("")
				}
				return nil
			}
			if xmlInline != "" || xmlFile != "" {
				xmlBody, err := readXMLSource(xmlInline, xmlFile)
				if err != nil {
					return err
				}
				if err := ops.UpdateJobConfigXML(cmd.Context(), locator, xmlBody); err != nil {
					return err
				}
				return printActionOK(env, mode, "job-set-config", "Updated job config.xml")
			}
			if renameTo != "" {
				if err := ops.RenameJob(cmd.Context(), locator, renameTo); err != nil {
					return err
				}
				return printActionOK(env, mode, "job-rename", "Renamed job to "+renameTo)
			}
			if delJob {
				if err := ops.DeleteJob(cmd.Context(), locator); err != nil {
					return err
				}
				return printActionOK(env, mode, "job-delete", "Deleted job")
			}
			if cmd.Flags().Changed("description") {
				if err := ops.SetJobDescription(cmd.Context(), locator, setDesc); err != nil {
					return err
				}
				return printActionOK(env, mode, "job-description", "Updated job description")
			}
			if wipeWS {
				if err := ops.WipeOutWorkspace(cmd.Context(), locator); err != nil {
					return err
				}
				return printActionOK(env, mode, "job-wipe-workspace", "Wiped job workspace")
			}
			if scanJob {
				if err := ops.ScanJob(cmd.Context(), locator); err != nil {
					return err
				}
				return printActionOK(env, mode, "job-scan", "Triggered folder/multibranch scan")
			}
			if lastAlias != "" {
				n, err := ops.BuildNumberAlias(cmd.Context(), locator, lastAlias)
				if err != nil {
					return err
				}
				return printStructured(env, mode, "buildNumber", "item", map[string]any{"alias": lastAlias, "number": n}, func() {
					fmt.Fprintf(env.Stdout, "%d\n", n)
				})
			}
			if enable || disable {
				action := "disable"
				if enable {
					action = "enable"
				}
				if err := ops.SetJobEnabled(cmd.Context(), locator, enable); err != nil {
					return err
				}
				return printActionOK(env, mode, action, "Job "+action+"d")
			}
			detail, err := ops.JobDetail(cmd.Context(), locator)
			if err != nil {
				return err
			}
			return printStructured(env, mode, "job", "item", detail, func() {
				name := detail.FullName
				if name == "" {
					name = detail.Name
				}
				env.println(env.outStyle().Bold(output.CleanLine(name)))
				fmt.Fprintf(env.Stdout, "  URL:       %s\n", detail.URL)
				fmt.Fprintf(env.Stdout, "  Buildable: %v\n", detail.Buildable)
				if detail.Color != "" {
					fmt.Fprintf(env.Stdout, "  Color:     %s\n", detail.Color)
				}
				if detail.LastBuild != nil {
					fmt.Fprintf(env.Stdout, "  Last:      #%d (%s)\n", detail.LastBuild.Number, detail.LastBuild.URL)
				}
				if len(detail.Parameters) > 0 {
					env.println("  Parameters:")
					for _, p := range detail.Parameters {
						fmt.Fprintf(env.Stdout, "    - %s (%s) default=%v\n", p.Name, p.Type, p.Default)
					}
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	cmd.Flags().BoolVar(&showConfig, "config", false, "Print job config.xml")
	cmd.Flags().BoolVar(&enable, "enable", false, "Enable the job")
	cmd.Flags().BoolVar(&disable, "disable", false, "Disable the job")
	cmd.Flags().BoolVar(&delJob, "delete", false, "Delete the job (POST /doDelete)")
	cmd.Flags().StringVar(&createName, "create", "", "Create a new job with this name (use --xml-data, --xml-file, or --copy-from)")
	cmd.Flags().StringVar(&folderLoc, "folder", "", "Optional folder locator for --create")
	cmd.Flags().StringVar(&copyFrom, "copy-from", "", "Copy existing job name when used with --create")
	cmd.Flags().StringVar(&renameTo, "rename", "", "Rename the job to a new name")
	cmd.Flags().StringVar(&xmlInline, "xml-data", "", "Inline config.xml payload (for --create or updating <job>)")
	cmd.Flags().StringVar(&xmlFile, "xml-file", "", "Path to config.xml file (for --create or updating <job>)")
	cmd.Flags().StringVar(&setDesc, "description", "", "Set the job or folder description")
	cmd.Flags().BoolVar(&wipeWS, "wipe-workspace", false, "Wipe the job workspace (POST /doWipeOutWorkspace)")
	cmd.Flags().BoolVar(&scanJob, "scan", false, "Trigger multibranch/organization folder scan")
	cmd.Flags().StringVar(&lastAlias, "last-number", "", "Resolve build number alias (lastBuild, lastSuccessfulBuild, lastFailedBuild, ...)")
	return cmd
}

func newTriggerCmd(env *Env) *cobra.Command {
	var f formatFlags
	var params []string
	var waitStart, waitComplete bool
	var pollSeconds int

	cmd := &cobra.Command{
		Use:   "trigger <job>",
		Short: "Trigger a new build for a job",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			locator, err := env.locator(cmd.Context(), args, "job", "trigger")
			if err != nil {
				return err
			}
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			paramMap := make(map[string]string, len(params))
			for _, kv := range params {
				k, v, ok := strings.Cut(kv, "=")
				if !ok || strings.TrimSpace(k) == "" {
					return apperr.New(apperr.KindUsage, "Invalid --param %q: expected KEY=VALUE", kv)
				}
				paramMap[strings.TrimSpace(k)] = v
			}
			ops, err := env.operations(locator)
			if err != nil {
				return err
			}
			res, err := ops.Trigger(cmd.Context(), locator, paramMap)
			if err != nil {
				return err
			}
			if (waitStart || waitComplete) && res.QueueID > 0 {
				interval := time.Duration(pollSeconds) * time.Second
				if interval <= 0 {
					interval = time.Second
				}
				binfo, err := ops.WaitForQueueBuild(cmd.Context(), res.QueueID, waitComplete, interval)
				if err != nil {
					return err
				}
				if binfo != nil {
					res.BuildNumber = binfo.Number
					res.BuildURL = binfo.URL
					res.Result = binfo.Result
				}
			}
			switch mode {
			case "json":
				env.println(output.JSON(res))
			case "xml":
				env.println(output.GenericXML("trigger", "item", res))
			default:
				if res.BuildNumber > 0 {
					msg := fmt.Sprintf("✓ Build #%d (%s)", res.BuildNumber, res.BuildURL)
					if res.Result != "" {
						msg += " — " + res.Result
					}
					env.println(env.outStyle().Green(msg))
				} else {
					env.println(env.outStyle().Green(fmt.Sprintf("✓ Queued %s (queue #%d)", res.Job, res.QueueID)))
				}
			}
			if waitComplete && res.Result != "" && res.Result != "SUCCESS" {
				return apperr.ErrFailuresFound
			}
			return nil
		},
	}
	addFormatFlags(cmd, &f, true)
	cmd.Flags().StringArrayVarP(&params, "param", "p", nil, "Build parameter as KEY=VALUE (repeatable)")
	cmd.Flags().BoolVar(&waitStart, "wait", false, "Wait until the queued build is assigned a build number")
	cmd.Flags().BoolVar(&waitComplete, "wait-complete", false, "Wait until the triggered build completes")
	cmd.Flags().IntVar(&pollSeconds, "poll-interval", 1, "Polling interval in seconds when waiting")
	return cmd
}

func newFolderCmd(env *Env) *cobra.Command {
	var f formatFlags
	var parent string
	cmd := &cobra.Command{
		Use:   "folder <name>",
		Short: "Create a CloudBees Folder at root or inside --parent",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			ops, err := env.operations(parent)
			if err != nil {
				return err
			}
			if err := ops.CreateFolder(cmd.Context(), parent, args[0]); err != nil {
				return err
			}
			return printActionOK(env, mode, "folder-create", "Created folder "+args[0])
		},
	}
	addFormatFlags(cmd, &f, false)
	cmd.Flags().StringVar(&parent, "parent", "", "Optional parent folder locator")
	return cmd
}
