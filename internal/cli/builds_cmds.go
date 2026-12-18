package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/jenkins"
	"github.com/aaronshaf/jk/internal/output"
	"github.com/spf13/cobra"
)

func newTestsCmd(env *Env) *cobra.Command {
	var f formatFlags
	var pg pageFlags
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
			report.Suites = paginateSuites(env, report.Suites, pg)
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
	addPageFlags(cmd, &pg, "test cases")
	cmd.Flags().BoolVar(&failedOnly, "failed", false, "Only include failed test cases")
	return cmd
}

func newArtifactsCmd(env *Env) *cobra.Command {
	var f formatFlags
	var pg pageFlags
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
			artifacts = paginate(env, artifacts, pg)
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
	addPageFlags(cmd, &pg, "artifacts")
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
	var pg pageFlags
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
			inputs = paginate(env, inputs, pg)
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
	addPageFlags(cmd, &pg, "inputs")
	cmd.Flags().StringVar(&proceedID, "proceed", "", "Approve and proceed with the given input ID")
	cmd.Flags().StringArrayVarP(&params, "param", "p", nil, "Input parameter KEY=VALUE (with --proceed)")
	cmd.Flags().StringVar(&abortID, "abort", "", "Abort the given input ID")
	cmd.MarkFlagsMutuallyExclusive("proceed", "abort")
	return cmd
}

func newRunsCmd(env *Env) *cobra.Command {
	var f formatFlags
	var pg pageFlags
	cmd := &cobra.Command{
		Use:   "runs <job>",
		Short: "List pipeline runs via /wfapi/runs (works without Blue Ocean)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			locator, err := env.locator(cmd.Context(), args, "job", "runs")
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
			runs, err := ops.WFAPIRuns(cmd.Context(), locator)
			if err != nil {
				return err
			}
			runs = paginate(env, runs, pg)
			return printStructured(env, mode, "runs", "run", runs, func() {
				if len(runs) == 0 {
					env.println(env.outStyle().Yellow("No pipeline runs found."))
					return
				}
				for _, r := range runs {
					fmt.Fprintf(env.Stdout, "  #%-6s %-12s %s\n", output.CleanLine(r.ID), r.Status, output.FormatDuration(float64(r.DurationMillis)))
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	addPageFlags(cmd, &pg, "runs")
	return cmd
}

func newChangesCmd(env *Env) *cobra.Command {
	var f formatFlags
	var pg pageFlags
	cmd := &cobra.Command{
		Use:   "changes <build>",
		Short: "List SCM changesets for a build",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			locator, err := env.locator(cmd.Context(), args, "build", "changes")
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
			changes, err := ops.BuildChanges(cmd.Context(), locator)
			if err != nil {
				return err
			}
			changes = paginate(env, changes, pg)
			return printStructured(env, mode, "changes", "change", changes, func() {
				if len(changes) == 0 {
					env.println(env.outStyle().Yellow("No SCM changes in this build."))
					return
				}
				for _, c := range changes {
					fmt.Fprintf(env.Stdout, "  %s %s (%s)\n", truncate(output.CleanLine(c.CommitID), 8), output.CleanLine(c.Message), output.CleanLine(c.Author))
				}
			})
		},
	}
	addFormatFlags(cmd, &f, true)
	addPageFlags(cmd, &pg, "changes")
	return cmd
}
