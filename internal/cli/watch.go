package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/output"
	"github.com/aaronshaf/jk/internal/platform"
	"github.com/aaronshaf/jk/internal/watch"
)

const (
	minWatchInterval = 10
	maxWatchInterval = 86400
	clearScreen      = "\x1b[2J\x1b[H"
)

var (
	stdoutIsScreen  func(io.Writer) bool
	stdinIsTTY      = isTerminal
	makeRawFn       = term.MakeRaw
	restoreTermFn   = func(fd int, st *term.State) error { return term.Restore(fd, st) }
	copyToClipboard = platform.CopyToClipboard
	runWatcher      = func(w *watch.Watcher, ctx context.Context, ui watch.UI) error { return w.Run(ctx, ui) }
)

func newWatchCmd(env *Env) *cobra.Command {
	var interval, limit int
	var noNotify, quiet bool
	cmd := &cobra.Command{
		Use:   "watch <pipeline>...",
		Short: "Monitor pipelines for new failures",
		RunE: func(cmd *cobra.Command, args []string) error {
			locators, err := watchLocators(cmd.Context(), env, args)
			if err != nil {
				return err
			}
			if len(locators) == 0 {
				return apperr.New(apperr.KindUsage, "Missing required argument <pipeline>. Provide one or more pipeline URLs to watch, as arguments or piped on stdin")
			}
			if interval > maxWatchInterval {
				return apperr.New(apperr.KindUsage, "--interval must be at most %d seconds", maxWatchInterval)
			}
			if interval < minWatchInterval {
				env.warn("Warning: Minimum interval is %d seconds\n", minWatchInterval)
				interval = minWatchInterval
			}
			if limit < 1 {
				return apperr.New(apperr.KindUsage, "--limit must be a positive number")
			}
			if limit > 100 {
				env.warn("Warning: Limit capped at 100 to prevent excessive API calls\n")
				limit = 100
			}
			ops, err := env.operations(locators...)
			if err != nil {
				return err
			}
			opts := watch.Options{Interval: time.Duration(interval) * time.Second, Limit: limit, Notify: !noNotify}
			w := watch.New(watch.OpsSource{Ops: ops}, platform.System{}, watch.RealClock{}, opts)
			return env.runWatch(cmd.Context(), w, locators, quiet)
		},
	}
	cmd.Flags().IntVar(&interval, "interval", 60, "Polling interval in seconds (minimum 10)")
	cmd.Flags().IntVar(&limit, "limit", 20, "Builds to fetch per poll (max 100)")
	cmd.Flags().BoolVar(&noNotify, "no-notify", false, "Disable desktop notifications")
	cmd.Flags().BoolVar(&quiet, "quiet", false, "Suppress status output")
	return cmd
}

func watchLocators(ctx context.Context, env *Env, args []string) ([]string, error) {
	var locators []string
	for _, a := range args {
		if a != "" {
			locators = append(locators, a)
		}
	}
	if len(locators) == 0 {
		s, err := env.stdinText(ctx)
		if err != nil {
			return nil, err
		}
		locators = strings.Fields(s)
	}
	return locators, nil
}

func isTerminal(v any) (*os.File, bool) {
	f, ok := v.(*os.File)
	return f, ok && term.IsTerminal(int(f.Fd()))
}

func (e *Env) runWatch(ctx context.Context, w *watch.Watcher, locators []string, quiet bool) error {
	st := e.outStyle()
	screen := output.IsTerminal(e.Stdout)
	if stdoutIsScreen != nil {
		screen = stdoutIsScreen(e.Stdout)
	}
	screen = screen && !quiet

	if !quiet {
		if screen {
			fmt.Fprint(e.Stdout, clearScreen)
		}
		e.println(st.Gray("Initializing watch..."))
	}
	invalid, err := w.Init(ctx, locators)
	for _, l := range invalid {
		fmt.Fprintln(e.Stderr, e.errStyle().Red("Invalid pipeline locator: "+l))
	}
	if err != nil {
		return err
	}

	ui := watch.UI{Out: e.Stdout, Style: st, Screen: screen, Quiet: quiet, Copy: e.copyFailure(w)}
	if in, ok := stdinIsTTY(e.Stdin); ok {
		old, err := makeRawFn(int(in.Fd()))
		if err == nil {
			defer func() { _ = restoreTermFn(int(in.Fd()), old) }()
			if screen {
				ui.Out = crlfWriter{e.Stdout}
			}
			ui.Keys = readKeys(in)
		}
	}
	err = runWatcher(w, ctx, ui)
	if err != nil && ctx.Err() != nil {
		return context.Canceled
	}
	return err
}

func (e *Env) copyFailure(w *watch.Watcher) func(context.Context, watch.Failure) string {
	s := e.outStyle()
	return func(ctx context.Context, f watch.Failure) string {
		reports, err := w.Report(ctx, f.Info)
		if err != nil {
			return s.Red(output.IconFailure + " Failed to fetch failure details")
		}
		smart := failuresFlags{smart: true}
		for i := range reports {
			reports[i].ConsoleOutput = filterConsole(reports[i].ConsoleOutput, smart, nil)
		}
		xml := output.FailuresXML(reports, output.FailuresXMLOptions{Smart: true})
		if copyToClipboard(ctx, xml) {
			return s.Green(fmt.Sprintf("%s Copied failures for #%s to clipboard", output.IconSuccess, f.Build.ID))
		}
		return s.Yellow(output.IconWarning + " Could not copy to clipboard (xclip/pbcopy not available)")
	}
}

func readKeys(r io.Reader) <-chan watch.Key {
	ch := make(chan watch.Key, 16)
	go func() {
		defer close(ch)
		buf := make([]byte, 64)
		for {
			n, err := r.Read(buf)
			for _, k := range watch.ParseKeys(buf[:n]) {
				ch <- k
			}
			if err != nil {
				return
			}
		}
	}()
	return ch
}

// crlfWriter restores carriage returns, which raw mode stops adding.
type crlfWriter struct{ w io.Writer }

func (c crlfWriter) Write(p []byte) (int, error) {
	s := strings.ReplaceAll(strings.ReplaceAll(string(p), "\r\n", "\n"), "\n", "\r\n")
	if _, err := io.WriteString(c.w, s); err != nil {
		return 0, err
	}
	return len(p), nil
}
