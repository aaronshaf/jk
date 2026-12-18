package cli

import (
	"io"

	"github.com/aaronshaf/jk/internal/apperr"
)

// ResolveCommand reports whether args name a real jk subcommand.
func ResolveCommand(args []string) error {
	root := newRoot(&Env{Stdout: io.Discard, Stderr: io.Discard, Stdin: io.NopCloser(nil)})
	cmd, _, err := root.Find(args)
	if err != nil || cmd == root {
		return apperr.New(apperr.KindUsage, "no such jk command: %v", args)
	}
	return nil
}
