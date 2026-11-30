package watch

import (
	"fmt"
	"strings"
	"time"

	"github.com/aaronshaf/jk/internal/output"
)

// RenderOptions control Render.
type RenderOptions struct {
	Style    output.Styler
	Now      time.Time
	Interval time.Duration
	// Screen adds the countdown and key hints used by the full-screen view.
	Screen bool
}

const rule = "────────────────────────────────────────────────────────────"

// Render draws the watch view as lines joined by "\n".
func Render(s Snapshot, o RenderOptions) string {
	st := o.Style
	var l []string
	plural := ""
	if len(s.Pipelines) > 1 {
		plural = "s"
	}
	l = append(l, st.Bold(fmt.Sprintf("Watching %d pipeline%s (polling every %ds)", len(s.Pipelines), plural, int(o.Interval/time.Second))))
	for _, p := range s.Pipelines {
		l = append(l, fmt.Sprintf("  %s %s %s", st.Cyan("•"), output.CleanLine(p.Name), st.Gray(fmt.Sprintf("(last: #%d)", p.HighWater))))
		if p.Err != "" {
			l = append(l, "    "+st.Red("Error: "+output.CleanLine(p.Err)))
		}
	}
	l = append(l, "")

	if o.Screen {
		if !s.LastCheck.IsZero() && !s.NextCheck.IsZero() {
			remaining := max(0, int((s.NextCheck.Sub(o.Now)+time.Second-1)/time.Second))
			l = append(l, fmt.Sprintf("Last check: %s %s Next in %ds", s.LastCheck.Format("3:04:05 PM"), st.Gray("|"), remaining))
		} else {
			l = append(l, st.Gray("Initializing..."))
		}
		l = append(l, st.Gray("[↑/↓] select | [c] copy | [r] refresh | [q] quit"))
		if s.Message != "" {
			l = append(l, s.Message)
		}
		l = append(l, "")
	}

	switch {
	case len(s.Failures) > 0:
		l = append(l, st.Gray(rule))
		for i, f := range s.Failures {
			l = append(l, FormatFailure(f, st, o.Now, i == s.Selected && o.Screen)...)
		}
		l = append(l, st.Gray(rule))
	case s.Polled:
		l = append(l, st.Green("Watching for failures..."))
	default:
		l = append(l, st.Gray("Connecting..."))
	}
	return strings.Join(l, "\n")
}

// FormatFailure renders one failed build and its failed nodes.
func FormatFailure(f Failure, st output.Styler, now time.Time, selected bool) []string {
	prefix := " "
	if selected {
		prefix = st.Cyan("▶")
	}
	when := ""
	if t := startTime(f.Build); !t.IsZero() {
		when = st.Gray(buildTime(t.Local(), now) + "  ")
	}
	content := fmt.Sprintf("%s %s  %s%s", f.Pipeline, st.Bold("#"+f.Build.ID), when, st.Gray(`"`+CommitMessage(f.Build)+`"`))
	if selected {
		content = st.Bold(content)
	}
	lines := []string{fmt.Sprintf("%s %s %s", prefix, st.Red("●"), content)}
	for _, n := range f.FailedNodes {
		lines = append(lines, fmt.Sprintf("    %s %s", st.Red(output.IconFailure), output.CleanLine(n)))
	}
	return lines
}

func buildTime(t, now time.Time) string {
	if t.Format("2006-01-02") == now.Local().Format("2006-01-02") {
		return t.Format("3:04 PM")
	}
	return t.Format("Jan 2, 3:04 PM")
}
