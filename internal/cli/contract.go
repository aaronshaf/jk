package cli

import (
	"io"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
)

// ResolveCommand reports whether args name a real jk subcommand.
func ResolveCommand(args []string) error {
	root := newRoot(&Env{Stdout: io.Discard, Stderr: io.Discard, Stdin: io.NopCloser(nil)})
	cmd, _, err := root.Find(args)
	if err != nil || cmd == root {
		return apperr.New(apperr.KindUsage, "no such jk command: %v", args)
	}
	for _, a := range args {
		if name, ok := strings.CutPrefix(a, "--"); ok && name != "" {
			name, _, _ = strings.Cut(name, "=")
			if cmd.Flag(name) == nil {
				return apperr.New(apperr.KindUsage, "%s has no flag --%s", cmd.CommandPath(), name)
			}
		}
	}
	return nil
}
