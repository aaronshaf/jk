package output

import "strings"

// CleanLine makes a server-provided string safe to print on one terminal line:
// escape sequences and control characters are removed and whitespace runs of
// newlines, tabs and carriage returns become single spaces. Without this a
// hostile job or stage name could retitle the terminal, clear the screen or
// forge output.
func CleanLine(s string) string {
	s = sanitizeXML(s)
	if !strings.ContainsAny(s, "\r\n\t") {
		return s
	}
	return strings.Join(strings.Fields(s), " ")
}

// CleanText is CleanLine for multi-line text such as console excerpts:
// newlines and tabs stay, escape sequences and other control characters go.
func CleanText(s string) string {
	return strings.ReplaceAll(sanitizeXML(s), "\r", "")
}
