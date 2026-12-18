// Package cli wires jk's commands to the jenkins, config and output packages.
package cli

import (
	"context"
	"errors"
	"fmt"
	"github.com/spf13/cobra"
	"io"
	"net/url"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
	"github.com/aaronshaf/jk/internal/jenkins"
	"github.com/aaronshaf/jk/internal/output"
)

// stdinReaderIsTTY reports whether stdin should be treated as a terminal (no piped reads).
var stdinReaderIsTTY = func(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

// Env carries process-level dependencies so commands can be tested.
type Env struct {
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	Version string
	Profile string
}

func (e *Env) outStyle() output.Styler { return output.NewStyler(e.Stdout) }
func (e *Env) errStyle() output.Styler { return output.NewStyler(e.Stderr) }

func (e *Env) println(s string) { fmt.Fprintln(e.Stdout, s) }
func (e *Env) warn(format string, args ...any) {
	fmt.Fprintf(e.Stderr, format, args...)
}

// stdinText returns piped stdin, trimmed, or "" when stdin is a terminal or
// empty. It is only called when a command has no positional locator.
func (e *Env) stdinText(ctx context.Context) (string, error) {
	if e.Stdin == nil {
		return "", nil
	}
	if f, ok := e.Stdin.(*os.File); ok && stdinReaderIsTTY(f) {
		return "", nil
	}
	type result struct {
		b   []byte
		err error
	}
	ch := make(chan result, 1)
	go func() {
		b, err := io.ReadAll(e.Stdin)
		ch <- result{b, err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-ch:
		if r.err != nil {
			return "", nil
		}
		return strings.TrimSpace(strings.TrimPrefix(string(r.b), "\uFEFF")), nil
	}
}

// locator returns args[0], or piped stdin when no argument was given.
func (e *Env) locator(ctx context.Context, args []string, what, command string) (string, error) {
	if len(args) > 0 && args[0] != "" {
		return args[0], nil
	}
	s, err := e.stdinText(ctx)
	if err != nil {
		return "", err
	}
	if s != "" {
		return s, nil
	}
	return "", apperr.New(apperr.KindUsage, "Missing required argument <%s>. Provide it as an argument or pipe it: echo '<%s>' | jk %s", what, what, command)
}

// operations builds the Jenkins client. Locators that name a different host
// than the configured Jenkins draw a warning, because jk always queries the
// configured server.
func (e *Env) operations(locators ...string) (*jenkins.Operations, error) {
	cfg, err := config.ReadProfile(e.Stderr, e.Profile)
	if err != nil {
		return nil, err
	}
	client, err := jenkins.NewClient(cfg, "jk/"+e.Version)
	if err != nil {
		return nil, err
	}
	for _, l := range locators {
		if h := locatorHost(l); h != "" && !strings.EqualFold(h, baseHost(client.BaseURL())) {
			e.warn("Warning: %q is on %s but the configured Jenkins is %s; querying %s\n", l, h, baseHost(client.BaseURL()), baseHost(client.BaseURL()))
		}
	}
	return &jenkins.Operations{Client: client}, nil
}

// structuredFormat returns "json" or "xml" when the command that failed was
// asked for machine-readable output, so scripts get errors in the same format
// as results.
func structuredFormat(cmd *cobra.Command) string {
	if cmd == nil {
		return ""
	}
	flag := func(name string) bool {
		f := cmd.Flags().Lookup(name)
		return f != nil && f.Value.String() == "true"
	}
	format := ""
	if f := cmd.Flags().Lookup("format"); f != nil {
		format = f.Value.String()
	}
	switch {
	case flag("json") || format == "json":
		return "json"
	case flag("xml") || format == "xml":
		return "xml"
	}
	return ""
}

// reportError prints err to stderr: JSON or XML when the command was run with
// --json, --xml or --format, plain text otherwise.
func (e *Env) reportError(cmd *cobra.Command, err error, verbose bool) {
	if err == nil || errors.Is(err, apperr.ErrFailuresFound) || errors.Is(err, context.Canceled) {
		return
	}
	if mode := structuredFormat(cmd); mode != "" {
		e.printStructuredError(cmd.Name(), mode, verbose, err)
		return
	}
	s := e.errStyle()
	fmt.Fprintln(e.Stderr, s.Red("Error: "+err.Error()))
	if ae, ok := apperr.As(err); ok && verbose {
		if ae.URL != "" {
			fmt.Fprintln(e.Stderr, s.Gray("URL: "+ae.URL))
		}
		if ae.Err != nil {
			fmt.Fprintln(e.Stderr, s.Gray(fmt.Sprintf("Cause: %v", ae.Err)))
		}
	}
}

func locatorHost(l string) string {
	if !strings.HasPrefix(l, "http://") && !strings.HasPrefix(l, "https://") {
		return ""
	}
	u, err := url.Parse(l)
	if err != nil {
		return ""
	}
	return u.Host
}

func baseHost(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	return u.Host
}

func (e *Env) printStructuredError(action, mode string, verbose bool, err error) {
	r := output.ActionResult{Status: "error", Action: action, Message: err.Error()}
	if ae, ok := apperr.As(err); ok && verbose {
		r.URL = ae.URL
		if ae.Err != nil {
			r.Cause = fmt.Sprint(ae.Err)
		}
	}
	if mode == "xml" {
		fmt.Fprintln(e.Stderr, output.ActionXML(r))
		return
	}
	fmt.Fprintln(e.Stderr, output.JSON(r))
}
