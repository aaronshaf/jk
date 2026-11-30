package output

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/aaronshaf/jk/internal/jenkins"
)

const xmlHeader = `<?xml version="1.0" encoding="UTF-8"?>`

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")

var ansiEscape = regexp.MustCompile(`\x1b(?:\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])`)

// sanitizeXML removes what XML 1.0 cannot carry: ANSI escape sequences, other
// control characters (tab, newline and carriage return stay) and invalid UTF-8.
func sanitizeXML(s string) string {
	s = ansiEscape.ReplaceAllString(s, "")
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return r
		case r < 0x20 || r == 0x7f || r == 0xFFFE || r == 0xFFFF:
			return -1
		}
		return r
	}, s)
}

// EscapeXML escapes the five XML special characters.
func EscapeXML(s string) string { return xmlEscaper.Replace(sanitizeXML(s)) }

// cdata wraps text in a CDATA section, splitting any "]]>" so the output stays
// well-formed.
func cdata(s string) string {
	return "<![CDATA[" + strings.ReplaceAll(sanitizeXML(s), "]]>", "]]]]><![CDATA[>") + "]]>"
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func orUnknown(s *string) string {
	if s == nil {
		return "UNKNOWN"
	}
	return *s
}

// NodesXML renders build nodes.
func NodesXML(nodes []jenkins.BuildNode) string {
	l := []string{xmlHeader, "<build>", fmt.Sprintf(`  <nodes count="%d">`, len(nodes))}
	for _, n := range nodes {
		l = append(l, "    <node>",
			"      <id>"+EscapeXML(n.ID)+"</id>",
			"      <displayName>"+EscapeXML(n.DisplayName)+"</displayName>",
			"      <state>"+EscapeXML(orUnknown(n.State))+"</state>")
		if n.Result != nil && *n.Result != "" {
			l = append(l, "      <result>"+EscapeXML(*n.Result)+"</result>")
		}
		if n.StartTime != nil && *n.StartTime != "" {
			l = append(l, "      <startTime>"+EscapeXML(*n.StartTime)+"</startTime>")
		}
		if n.DurationInMillis != nil {
			l = append(l, "      <durationInMillis>"+num(*n.DurationInMillis)+"</durationInMillis>")
		}
		l = append(l, "    </node>")
	}
	l = append(l, "  </nodes>", "</build>")
	return strings.Join(l, "\n")
}

// FailuresXMLOptions describes how console output was filtered.
type FailuresXMLOptions struct {
	Tail  int
	Grep  string
	Smart bool
}

// FailuresXML renders failure reports grouped by build.
func FailuresXML(failures []jenkins.FailureReport, o FailuresXMLOptions) string {
	mode := "full"
	switch {
	case o.Smart:
		mode = "smart"
	case o.Tail > 0:
		mode = "tail"
	case o.Grep != "":
		mode = "grep"
	}
	l := []string{xmlHeader, fmt.Sprintf(`<failures mode="%s">`, mode),
		"  <metadata>",
		fmt.Sprintf("    <totalFailures>%d</totalFailures>", len(failures)),
		"    <analysisMethod>" + mode + "</analysisMethod>"}
	switch {
	case o.Tail > 0:
		l = append(l, fmt.Sprintf("    <tailLines>%d</tailLines>", o.Tail))
	case o.Grep != "":
		l = append(l, "    <grepPattern>"+EscapeXML(o.Grep)+"</grepPattern>")
	case o.Smart:
		l = append(l, "    <smartMode>true</smartMode>",
			"    <description>Last 100 lines + all error/fail/exception/fatal lines</description>")
	}
	l = append(l, "  </metadata>", "  <builds>")

	for _, g := range GroupByBuild(failures) {
		l = append(l, "    <build>",
			"      <pipeline>"+EscapeXML(g.Pipeline)+"</pipeline>",
			"      <buildNumber>"+EscapeXML(g.BuildNumber)+"</buildNumber>",
			"      <nodes>")
		for _, f := range g.Failures {
			l = append(l, "        <node>",
				"          <id>"+EscapeXML(f.NodeID)+"</id>",
				"          <displayName>"+EscapeXML(f.DisplayName)+"</displayName>",
				"          <result>"+EscapeXML(f.Result)+"</result>",
				"          <url>"+EscapeXML(f.URL)+"</url>")
			if f.ConsoleOutput != nil && *f.ConsoleOutput != "" {
				l = append(l, "          <consoleOutput>"+"<![CDATA[", strings.ReplaceAll(sanitizeXML(*f.ConsoleOutput), "]]>", "]]]]><![CDATA[>"), "]]></consoleOutput>")
			}
			l = append(l, "        </node>")
		}
		l = append(l, "      </nodes>", "    </build>")
	}
	l = append(l, "  </builds>", "</failures>")
	return strings.Join(l, "\n")
}

// BuildsXML renders a run list.
func BuildsXML(builds []jenkins.BuildSummary) string {
	l := []string{xmlHeader, "<builds>"}
	for _, b := range builds {
		l = append(l, "  <build>", "    <id>"+EscapeXML(b.ID)+"</id>")
		if b.Result != nil && *b.Result != "" {
			l = append(l, "    <result>"+EscapeXML(*b.Result)+"</result>")
		}
		l = append(l, "    <state>"+EscapeXML(orUnknown(b.State))+"</state>")
		if b.StartTime != nil && *b.StartTime != "" {
			l = append(l, "    <startTime>"+EscapeXML(*b.StartTime)+"</startTime>")
		}
		if b.DurationInMillis != nil && *b.DurationInMillis != 0 {
			l = append(l, "    <durationInMillis>"+num(*b.DurationInMillis)+"</durationInMillis>")
		}
		l = append(l, "    <url>"+EscapeXML(b.Links.Self.Href)+"</url>")
		if len(b.ChangeSet) > 0 {
			l = append(l, "    <changeSet>")
			for _, c := range b.ChangeSet {
				l = append(l, "      <change>",
					"        <commitId>"+EscapeXML(c.CommitID)+"</commitId>",
					"        <message>"+cdata(c.Msg)+"</message>",
					"      </change>")
			}
			l = append(l, "    </changeSet>")
		}
		l = append(l, "  </build>")
	}
	l = append(l, "</builds>")
	return strings.Join(l, "\n")
}

// ActionXML renders the result of stop or retrigger.
func ActionXML(r ActionResult) string {
	if r.Status == "ok" {
		return xmlHeader + "\n" + fmt.Sprintf(`<result status="ok" action="%s"/>`, r.Action)
	}
	out := xmlHeader + "\n" + fmt.Sprintf(`<result status="error" action="%s">`, r.Action) +
		"\n  <message>" + EscapeXML(r.Message) + "</message>"
	if r.URL != "" {
		out += "\n  <url>" + EscapeXML(r.URL) + "</url>"
	}
	if r.Cause != "" {
		out += "\n  <cause>" + EscapeXML(r.Cause) + "</cause>"
	}
	return out + "\n</result>"
}
