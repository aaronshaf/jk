package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/jenkins"
	"github.com/aaronshaf/jk/internal/output"
)

func newAPICmd(env *Env) *cobra.Command {
	var data string
	var contentType string
	var tree string
	var depth int
	var include bool

	cmd := &cobra.Command{
		Use:   "api <method> <path>",
		Short: "Send a raw authenticated request to the Jenkins REST API",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			method := strings.ToUpper(strings.TrimSpace(args[0]))
			apiPath := strings.TrimSpace(args[1])
			if apiPath == "" {
				return apperr.New(apperr.KindUsage, "API path is required")
			}
			if !strings.HasPrefix(apiPath, "/") {
				apiPath = "/" + apiPath
			}
			if tree != "" || depth > 0 {
				u, err := url.Parse(apiPath)
				if err != nil {
					return apperr.Wrap(apperr.KindUsage, err, "Invalid API path %q: %v", apiPath, err)
				}
				q := u.Query()
				if tree != "" {
					q.Set("tree", tree)
				}
				if depth > 0 {
					q.Set("depth", strconv.Itoa(depth))
				}
				u.RawQuery = q.Encode()
				apiPath = u.String()
			}
			ops, err := env.operations()
			if err != nil {
				return err
			}
			var body []byte
			if data != "" {
				body = []byte(data)
			}
			resp, err := ops.RawAPI(cmd.Context(), method, apiPath, contentType, body)
			if err != nil {
				return err
			}
			if include {
				fmt.Fprintf(env.Stdout, "HTTP %d\n", resp.Status)
				if resp.ContentType != "" {
					fmt.Fprintf(env.Stdout, "Content-Type: %s\n", resp.ContentType)
				}
				if resp.Location != "" {
					fmt.Fprintf(env.Stdout, "Location: %s\n", resp.Location)
				}
				fmt.Fprintln(env.Stdout)
			}
			if len(resp.Body) > 0 {
				var pretty bytes.Buffer
				if json.Indent(&pretty, resp.Body, "", "  ") == nil {
					env.println(pretty.String())
				} else {
					fmt.Fprint(env.Stdout, string(resp.Body))
					if !bytes.HasSuffix(resp.Body, []byte("\n")) {
						env.println("")
					}
				}
			}
			if resp.Status == 401 || resp.Status == 403 {
				return &apperr.Error{Kind: apperr.KindAuth, Message: fmt.Sprintf("HTTP %d", resp.Status), StatusCode: resp.Status}
			}
			if resp.Status == 404 {
				return &apperr.Error{Kind: apperr.KindNotFound, Message: fmt.Sprintf("HTTP 404: %s", apiPath), StatusCode: 404}
			}
			if resp.Status >= 400 {
				return &apperr.Error{Kind: apperr.KindNetwork, Message: fmt.Sprintf("HTTP %d", resp.Status), StatusCode: resp.Status}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&data, "data", "d", "", "Request body payload")
	cmd.Flags().StringVar(&contentType, "content-type", "", "Request Content-Type header")
	cmd.Flags().StringVar(&tree, "tree", "", "Jenkins tree query parameter")
	cmd.Flags().IntVar(&depth, "depth", 0, "Jenkins depth query parameter")
	cmd.Flags().BoolVarP(&include, "include", "i", false, "Include response status and key headers")
	return cmd
}

func newJobsCmd(env *Env) *cobra.Command {
	var f formatFlags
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
			jobs, err := ops.Jobs(cmd.Context(), folder)
			if err != nil {
				return err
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

func newQueueCmd(env *Env) *cobra.Command {
	var f formatFlags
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

func newTestsCmd(env *Env) *cobra.Command {
	var f formatFlags
	var failedOnly bool
	cmd := &cobra.Command{
		Use:   "tests <build>",
		Short: "Show JUnit/xUnit test results for a build",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			locator, err := env.locator(cmd.Context(), args, "build", "tests")
			if err != nil {
				return err
			}
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			ops, err := env.operations(locator)
			if err != nil {
				return err
			}
			report, err := ops.TestReport(cmd.Context(), locator)
			if err != nil {
				return err
			}
			if failedOnly {
				filtered := &jenkins.TestReport{
					FailCount: report.FailCount,
					PassCount: report.PassCount,
					SkipCount: report.SkipCount,
					Duration:  report.Duration,
					Suites:    []jenkins.TestSuite{},
				}
				for _, s := range report.Suites {
					var cases []jenkins.TestCase
					for _, c := range s.Cases {
						if c.Status == "FAILED" || c.Status == "REGRESSION" {
							cases = append(cases, c)
						}
					}
					if len(cases) > 0 {
						filtered.Suites = append(filtered.Suites, jenkins.TestSuite{
							Name:     s.Name,
							Duration: s.Duration,
							Cases:    cases,
						})
					}
				}
				report = filtered
			}
			switch mode {
			case "json":
				env.println(output.JSON(report))
			case "xml":
				env.println(output.GenericXML("testReport", "suite", report))
			default:
				fmt.Fprintf(env.Stdout, "Tests: %d passed, %d failed, %d skipped (%.2fs)\n",
					report.PassCount, report.FailCount, report.SkipCount, report.Duration)
				for _, s := range report.Suites {
					for _, c := range s.Cases {
						fmt.Fprintf(env.Stdout, "  [%s] %s.%s (%.2fs)\n", c.Status, output.CleanLine(c.ClassName), output.CleanLine(c.Name), c.Duration)
						if c.ErrorDetails != "" {
							fmt.Fprintf(env.Stdout, "    %s\n", output.CleanLine(c.ErrorDetails))
						}
					}
				}
			}
			if report.FailCount > 0 {
				return apperr.ErrFailuresFound
			}
			return nil
		},
	}
	addFormatFlags(cmd, &f, true)
	cmd.Flags().BoolVar(&failedOnly, "failed", false, "Only include failed test cases")
	return cmd
}

func newArtifactsCmd(env *Env) *cobra.Command {
	var f formatFlags
	var downloadPath string
	var outFile string
	var asZip bool
	cmd := &cobra.Command{
		Use:   "artifacts <build>",
		Short: "List or download archived build artifacts (or --zip archive)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			locator, err := env.locator(cmd.Context(), args, "build", "artifacts")
			if err != nil {
				return err
			}
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			ops, err := env.operations(locator)
			if err != nil {
				return err
			}
			if asZip {
				return streamZipOut(env, outFile, func(dst io.Writer) error {
					return ops.DownloadArtifactsZip(cmd.Context(), locator, dst)
				})
			}
			if downloadPath != "" {
				return streamZipOut(env, outFile, func(dst io.Writer) error {
					return ops.DownloadArtifact(cmd.Context(), locator, downloadPath, dst)
				})
			}
			info, err := ops.BuildInfo(cmd.Context(), locator)
			if err != nil {
				return err
			}
			artifacts := info.Artifacts
			if artifacts == nil {
				artifacts = []jenkins.Artifact{}
			}
			switch mode {
			case "json":
				env.println(output.JSON(artifacts))
			case "xml":
				env.println(output.GenericXML("artifacts", "artifact", artifacts))
			default:
				if len(artifacts) == 0 {
					env.println(env.outStyle().Yellow("No artifacts found."))
					return nil
				}
				for _, a := range artifacts {
					env.println("  " + output.CleanLine(a.RelativePath))
				}
			}
			return nil
		},
	}
	addFormatFlags(cmd, &f, true)
	cmd.Flags().StringVar(&downloadPath, "download", "", "Download a specific artifact relativePath to stdout or --out")
	cmd.Flags().BoolVar(&asZip, "zip", false, "Download all artifacts as archive.zip to stdout or --out")
	cmd.Flags().StringVarP(&outFile, "out", "o", "", "Write downloaded artifact/zip to file")
	return cmd
}

func newStagesCmd(env *Env) *cobra.Command {
	var f formatFlags
	var nodeLogID, nodeDetailID string
	cmd := &cobra.Command{
		Use:   "stages <build>",
		Short: "Show pipeline stages, stage detail, or stage node log via wfapi (works without Blue Ocean)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			locator, err := env.locator(cmd.Context(), args, "build", "stages")
			if err != nil {
				return err
			}
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			ops, err := env.operations(locator)
			if err != nil {
				return err
			}
			if nodeDetailID != "" {
				detail, err := ops.WFAPINodeDescribe(cmd.Context(), locator, nodeDetailID)
				if err != nil {
					return err
				}
				return printStructured(env, mode, "stageDetail", "node", detail, func() {
					fmt.Fprintf(env.Stdout, "Stage %s (%s) — %d flow nodes\n", output.CleanLine(detail.Name), detail.Status, len(detail.StageFlowNodes))
				})
			}
			if nodeLogID != "" {
				logResp, err := ops.WFAPINodeLog(cmd.Context(), locator, nodeLogID)
				if err != nil {
					return err
				}
				return printStructured(env, mode, "stageLog", "item", logResp, func() {
					fmt.Fprint(env.Stdout, logResp.Text)
					if !strings.HasSuffix(logResp.Text, "\n") {
						env.println("")
					}
				})
			}
			run, err := ops.WFAPIDescribe(cmd.Context(), locator)
			if err != nil {
				return err
			}
			return printStructured(env, mode, "stages", "stage", run, func() {
				fmt.Fprintf(env.Stdout, "Build %s (%s)\n", output.CleanLine(run.Name), run.Status)
				for _, st := range run.Stages {
					fmt.Fprintf(env.Stdout, "  %-12s %-30s %s\n", st.Status, output.CleanLine(st.Name), output.FormatDuration(float64(st.DurationMillis)))
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	cmd.Flags().StringVar(&nodeLogID, "node-log", "", "Fetch /execution/node/<id>/wfapi/log for a stage/node ID")
	cmd.Flags().StringVar(&nodeDetailID, "node-detail", "", "Fetch /execution/node/<id>/wfapi/describe for a stage/node ID")
	return cmd
}

func newInputCmd(env *Env) *cobra.Command {
	var f formatFlags
	var proceedID, abortID string
	var params []string
	cmd := &cobra.Command{
		Use:   "input <build>",
		Short: "List, approve, or abort paused pipeline input steps",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			locator, err := env.locator(cmd.Context(), args, "build", "input")
			if err != nil {
				return err
			}
			mode, err := f.resolve()
			if err != nil {
				return err
			}
			ops, err := env.operations(locator)
			if err != nil {
				return err
			}
			if proceedID != "" {
				paramMap := make(map[string]string, len(params))
				for _, kv := range params {
					k, v, ok := strings.Cut(kv, "=")
					if !ok || strings.TrimSpace(k) == "" {
						return apperr.New(apperr.KindUsage, "Invalid --param %q: expected KEY=VALUE", kv)
					}
					paramMap[strings.TrimSpace(k)] = v
				}
				if err := ops.SubmitInput(cmd.Context(), locator, proceedID, paramMap); err != nil {
					return err
				}
				return printActionOK(env, mode, "input-proceed", "Approved input "+proceedID)
			}
			if abortID != "" {
				if err := ops.AbortInput(cmd.Context(), locator, abortID); err != nil {
					return err
				}
				return printActionOK(env, mode, "input-abort", "Aborted input "+abortID)
			}
			inputs, err := ops.PendingInputs(cmd.Context(), locator)
			if err != nil {
				return err
			}
			return printStructured(env, mode, "inputs", "input", inputs, func() {
				if len(inputs) == 0 {
					env.println(env.outStyle().Yellow("No pending input steps."))
					return
				}
				for _, in := range inputs {
					fmt.Fprintf(env.Stdout, "  %s: %s\n", output.CleanLine(in.ID), output.CleanLine(in.Message))
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	cmd.Flags().StringVar(&proceedID, "proceed", "", "Approve and proceed with the given input ID")
	cmd.Flags().StringArrayVarP(&params, "param", "p", nil, "Input parameter KEY=VALUE (with --proceed)")
	cmd.Flags().StringVar(&abortID, "abort", "", "Abort the given input ID")
	cmd.MarkFlagsMutuallyExclusive("proceed", "abort")
	return cmd
}

func newAgentsCmd(env *Env) *cobra.Command {
	var f formatFlags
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

func newViewsCmd(env *Env) *cobra.Command {
	var f formatFlags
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
			return printStructured(env, mode, "views", "view", views, func() {
				for _, v := range views {
					fmt.Fprintf(env.Stdout, "  %-20s %s\n", output.CleanLine(v.Name), v.URL)
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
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

func newPluginsCmd(env *Env) *cobra.Command {
	var f formatFlags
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
