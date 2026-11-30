// Package platform talks to the operating system: clipboard and notifications.
package platform

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Swapped in tests so no real process is spawned.
var (
	goos       = runtime.GOOS
	runCommand = execCommand
)

func execCommand(ctx context.Context, name string, args []string, stdin string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(stdin)
	cmd.WaitDelay = 2 * time.Second
	return cmd.Run()
}

// CopyToClipboard copies text to the system clipboard and reports success.
// macOS uses pbcopy; Linux tries xclip, then xsel. Text goes over stdin.
func CopyToClipboard(ctx context.Context, text string) bool {
	switch goos {
	case "darwin":
		return runCommand(ctx, "pbcopy", nil, text) == nil
	case "linux":
		if runCommand(ctx, "xclip", []string{"-selection", "clipboard"}, text) == nil {
			return true
		}
		return runCommand(ctx, "xsel", []string{"--clipboard", "--input"}, text) == nil
	}
	return false
}
