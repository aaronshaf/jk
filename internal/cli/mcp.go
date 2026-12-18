package cli

import (
	"bytes"
	"context"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/mcp"
)

const (
	defaultMCPPollInterval = 30 * time.Second
	minMCPPollInterval     = 5 * time.Second
)

func newMCPCmd(env *Env) *cobra.Command {
	var readOnly bool
	var pollInterval time.Duration

	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run the built-in MCP (Model Context Protocol) JSON-RPC 2.0 stdio server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if pollInterval < minMCPPollInterval {
				return apperr.New(apperr.KindUsage, "--poll-interval must be at least %s to protect your Jenkins server", minMCPPollInterval)
			}
			runner := func(ctx context.Context, cliArgs []string, stdin, profile string) (string, string, int) {
				var out, errb bytes.Buffer
				subEnv := &Env{
					Stdin:   strings.NewReader(stdin),
					Stdout:  &out,
					Stderr:  &errb,
					Version: env.Version,
					Profile: profile,
				}
				if subEnv.Profile == "" {
					subEnv.Profile = env.Profile
				}
				code := Execute(ctx, cliArgs, subEnv)
				return out.String(), errb.String(), code
			}
			srv := mcp.NewServer(
				env.Version,
				runner,
				mcp.WithReadOnly(readOnly),
				mcp.WithPollInterval(pollInterval),
			)
			return srv.Serve(cmd.Context(), env.Stdin, env.Stdout)
		},
	}
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "Expose only read-only tools and reject mutating calls")
	cmd.Flags().DurationVar(&pollInterval, "poll-interval", defaultMCPPollInterval, "Polling cadence for resource subscriptions and MCP events (min 5s)")
	return cmd
}
