// Package output renders jk results as human text, JSON or XML.
package output

import (
	"fmt"
	"io"
	"os"

	"golang.org/x/term"
)

// Icons used in human output.
const (
	IconSuccess    = "✓"
	IconFailure    = "✗"
	IconWarning    = "⚠"
	IconUnknown    = "○"
	IconArrowRight = "→"
)

const reset = "\x1b[0m"

// Styler applies ANSI styles when enabled.
type Styler struct{ Enabled bool }

// NewStyler enables color when w is a terminal and NO_COLOR is unset.
func NewStyler(w io.Writer) Styler {
	if os.Getenv("NO_COLOR") != "" {
		return Styler{}
	}
	return Styler{Enabled: IsTerminal(w)}
}

// IsTerminal reports whether w is, or wraps, a terminal.
func IsTerminal(w io.Writer) bool {
	f, ok := w.(interface{ Fd() uintptr })
	return ok && term.IsTerminal(int(f.Fd()))
}

func (s Styler) wrap(code, text string) string {
	if !s.Enabled {
		return text
	}
	return code + text + reset
}

func (s Styler) Red(t string) string    { return s.wrap("\x1b[31m", t) }
func (s Styler) Green(t string) string  { return s.wrap("\x1b[32m", t) }
func (s Styler) Yellow(t string) string { return s.wrap("\x1b[33m", t) }
func (s Styler) Cyan(t string) string   { return s.wrap("\x1b[36m", t) }
func (s Styler) Gray(t string) string   { return s.wrap("\x1b[90m", t) }
func (s Styler) Bold(t string) string   { return s.wrap("\x1b[1m", t) }

// StatusIcon returns the icon for a build result.
func StatusIcon(result *string) string {
	if result == nil {
		return IconUnknown
	}
	switch *result {
	case "SUCCESS":
		return IconSuccess
	case "FAILURE":
		return IconFailure
	case "UNSTABLE":
		return IconWarning
	}
	return IconUnknown
}

// Colored paints text by result: green success, red failure, yellow unstable,
// gray otherwise.
func (s Styler) Colored(result *string, text string) string {
	if result != nil {
		switch *result {
		case "SUCCESS":
			return s.Green(text)
		case "FAILURE":
			return s.Red(text)
		case "UNSTABLE":
			return s.Yellow(text)
		}
	}
	return s.Gray(text)
}

// FormatDuration renders milliseconds as "1h 2m 3s", "2m 3s" or "3s".
func FormatDuration(ms float64) string {
	seconds := int64(ms / 1000)
	minutes := seconds / 60
	hours := minutes / 60
	switch {
	case hours > 0:
		return fmt.Sprintf("%dh %dm %ds", hours, minutes%60, seconds%60)
	case minutes > 0:
		return fmt.Sprintf("%dm %ds", minutes, seconds%60)
	}
	return fmt.Sprintf("%ds", seconds)
}
