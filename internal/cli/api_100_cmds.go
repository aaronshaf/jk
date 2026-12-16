package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/output"
)

func newRunsCmd(env *Env) *cobra.Command {
	var f formatFlags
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
	return cmd
}

func newChangesCmd(env *Env) *cobra.Command {
	var f formatFlags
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

// streamZipOut opens outFile or returns env.Stdout for --zip downloads.
func streamZipOut(env *Env, outFile string, fn func(w io.Writer) error) error {
	var dst io.Writer = env.Stdout
	if outFile != "" {
		fh, err := os.Create(outFile)
		if err != nil {
			return apperr.Wrap(apperr.KindInternal, err, "Cannot create output file: %v", err)
		}
		defer func() { _ = fh.Close() }()
		dst = fh
	}
	return fn(dst)
}
