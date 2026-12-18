package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
)

var (
	readPassword = func(fd int) ([]byte, error) { return term.ReadPassword(fd) }
	termGetState = term.GetState
	termRestore  = term.Restore
)

type prompter struct {
	ctx context.Context
	env *Env
	in  *bufio.Reader
}

// readBlocking runs a blocking read so Ctrl-C (which the signal context turns
// into cancellation) can interrupt a prompt.
func readBlocking[T any](ctx context.Context, read func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	ch := make(chan result, 1)
	go func() {
		v, err := read()
		ch <- result{v, err}
	}()
	select {
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	case r := <-ch:
		return r.v, r.err
	}
}

func (p *prompter) ask(question string) (string, error) {
	fmt.Fprint(p.env.Stdout, question)
	line, err := readBlocking(p.ctx, func() (string, error) { return p.in.ReadString('\n') })
	if errors.Is(err, context.Canceled) {
		return "", err
	}
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", setupEOF(err)
	}
	return strings.TrimSpace(strings.TrimPrefix(line, "\uFEFF")), nil
}

func setupEOF(err error) error {
	if errors.Is(err, io.EOF) {
		return apperr.New(apperr.KindConfig, "Setup failed: input ended before setup finished")
	}
	return apperr.Wrap(apperr.KindConfig, err, "Setup failed: %v", err)
}

// askSecret reads without echo on a terminal and a plain line otherwise.
func (p *prompter) askSecret(question string) (string, error) {
	f, ok := stdinIsTTY(p.env.Stdin)
	if !ok {
		return p.ask(question)
	}
	fmt.Fprint(p.env.Stdout, question)
	saved, _ := termGetState(int(f.Fd()))
	b, err := readBlocking(p.ctx, func() ([]byte, error) { return readPassword(int(f.Fd())) })
	if saved != nil {
		_ = termRestore(int(f.Fd()), saved)
	}
	fmt.Fprintln(p.env.Stdout)
	if errors.Is(err, context.Canceled) {
		return "", err
	}
	if err != nil {
		return "", setupEOF(err)
	}
	return strings.TrimSpace(string(b)), nil
}

func (p *prompter) required(question, emptyMsg string, secret bool) (string, error) {
	for {
		var v string
		var err error
		if secret {
			v, err = p.askSecret(question)
		} else {
			v, err = p.ask(question)
		}
		if err != nil {
			return "", err
		}
		if v != "" {
			return v, nil
		}
		fmt.Fprintln(p.env.Stderr, emptyMsg)
	}
}

func newSetupCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Interactive setup wizard",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if config.Exists() {
				env.println(env.outStyle().Yellow("\nConfiguration already exists at: " + config.Path(env.Stderr)))
				env.println("Running setup wizard will overwrite the existing configuration.\n")
			}
			var in io.Reader = os.Stdin
			if env.Stdin != nil {
				in = env.Stdin
			}
			return runSetup(&prompter{ctx: cmd.Context(), env: env, in: bufio.NewReader(in)})
		},
	}
}

func runSetup(p *prompter) error {
	e := p.env
	e.println("\n=== Jenkins CLI Setup ===\n")

	method, err := promptAuthMethod(p)
	if err != nil {
		return err
	}
	if method == "env" {
		return setupEnv(e)
	}
	return setupDirect(p)
}

func promptAuthMethod(p *prompter) (string, error) {
	for {
		p.env.println("How would you like to configure jk?\n")
		p.env.println("  1. Environment variables (recommended - most secure)")
		p.env.println("  2. Config file (stores credentials in plain text)\n")
		choice, err := p.ask("Enter your choice (1 or 2): ")
		if err != nil {
			return "", err
		}
		switch choice {
		case "1":
			return "env", nil
		case "2":
			return "direct", nil
		}
		fmt.Fprintln(p.env.Stderr, "Invalid choice. Please enter 1 or 2.")
	}
}

func setupEnv(e *Env) error {
	if err := config.Write(&config.Config{Auth: config.Auth{Type: "env"}}); err != nil {
		return setupFailed(err)
	}
	e.println("\n✓ Configuration saved to: " + config.Path(nil) + "\n")
	e.println("📋 Required Environment Variables\n")
	e.println("Add these to your shell profile (~/.bashrc, ~/.zshrc, etc.):\n")
	e.println("  export JENKINS_URL='https://jenkins.example.com'")
	e.println("  export JENKINS_USERNAME='your-username'")
	e.println("  export JENKINS_API_TOKEN='your-api-token'\n")
	e.println("🔑 Getting your Jenkins API token\n")
	e.println("1️⃣  Go to your Jenkins instance")
	e.println("2️⃣  Click on your username in the upper right corner")
	e.println("3️⃣  Click 'Configure' in the left sidebar")
	e.println("4️⃣  Scroll down to the 'API Token' section")
	e.println("5️⃣  Click 'Add new Token' and give it a name (e.g., 'jk-cli')")
	e.println("6️⃣  Copy the generated token\n")
	e.println("After setting environment variables, reload your shell:")
	e.println("  source ~/.zshrc  # or ~/.bashrc\n")
	e.println("Then verify with:")
	e.println("  jk build <your-build-url>\n")
	return nil
}

func setupDirect(p *prompter) error {
	e := p.env
	e.println("\n⚠️  Warning: This will store credentials in plain text!")
	e.println("   Consider using environment variables instead.\n")

	ok, err := p.ask("Continue with config file? (y/n): ")
	if err != nil {
		return err
	}
	if ok = strings.ToLower(ok); ok != "y" && ok != "yes" {
		e.println("Setup cancelled.")
		return nil
	}

	url, err := promptURL(p)
	if err != nil {
		return err
	}
	user, err := p.required("Enter your Jenkins username: ", "Username cannot be empty", false)
	if err != nil {
		return err
	}

	e.println("\n🔑 Getting your Jenkins API token\n")
	e.println("1️⃣  Go to your Jenkins instance:")
	e.println("   " + url)
	e.println("2️⃣  Click on your username in the upper right corner")
	e.println("3️⃣  Click 'Configure' in the left sidebar")
	e.println("4️⃣  Scroll down to the 'API Token' section")
	e.println("5️⃣  Click 'Add new Token' and give it a name (e.g., 'jk-cli')")
	e.println("6️⃣  Copy the generated token and paste it below\n")
	token, err := p.required("Enter your Jenkins API token: ", "API token cannot be empty", true)
	if err != nil {
		return err
	}

	if err := config.Write(config.New(url, user, token)); err != nil {
		return setupFailed(err)
	}
	e.println("\n✓ Configuration saved to: " + config.Path(nil))
	e.println("\nCredentials stored with secure file permissions (600).")
	e.println("Consider using environment variables for better security (run 'jk setup' again to switch).\n")
	return nil
}

func promptURL(p *prompter) (string, error) {
	for {
		u, err := p.required("Enter your Jenkins base URL (e.g., https://jenkins.example.com): ", "Jenkins URL cannot be empty", false)
		if err != nil {
			return "", err
		}
		u = strings.TrimRight(u, "/")
		if err := config.ValidateBaseURL(u); err == nil {
			return u, nil
		} else {
			fmt.Fprintln(p.env.Stderr, err.Error())
		}
	}
}

func setupFailed(err error) error {
	return apperr.Wrap(apperr.KindConfig, err, "Setup failed: %v", err)
}
