package platform

import (
	"context"
	"strings"
)

// Notification is a desktop notification.
type Notification struct {
	Title    string
	Subtitle string
	Body     string
	Sound    bool
}

var appleScriptEscaper = strings.NewReplacer(
	`\`, `\\`,
	`"`, `\"`,
	"\n", `\n`,
	"\r", `\r`,
	"\t", `\t`,
)

func appleScript(n Notification) string {
	s := `display notification "` + appleScriptEscaper.Replace(n.Body) + `" with title "` + appleScriptEscaper.Replace(n.Title) + `"`
	if n.Subtitle != "" {
		s += ` subtitle "` + appleScriptEscaper.Replace(n.Subtitle) + `"`
	}
	if n.Sound {
		s += ` sound name "default"`
	}
	return s
}

// Notify shows a desktop notification. Unsupported platforms are a no-op.
// Text never reaches a shell: osascript reads its script from stdin and
// notify-send gets argv.
func Notify(ctx context.Context, n Notification) error {
	switch goos {
	case "darwin":
		return runCommand(ctx, "osascript", []string{"-"}, appleScript(n))
	case "linux":
		body := n.Body
		if n.Subtitle != "" {
			body = n.Subtitle + "\n" + n.Body
		}
		return runCommand(ctx, "notify-send", []string{"--urgency=critical", "--app-name=jk", "--", n.Title, body}, "")
	}
	return nil
}

// System implements the notifier and clipboard used by the watch command.
type System struct{}

// Notify sends n and ignores failures; notifications are best effort.
func (System) Notify(ctx context.Context, n Notification) { _ = Notify(ctx, n) }

// Copy copies text to the clipboard.
func (System) Copy(ctx context.Context, text string) bool { return CopyToClipboard(ctx, text) }
