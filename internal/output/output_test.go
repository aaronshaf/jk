package output

import (
	"os"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/jenkins"
)

func sp(s string) *string   { return &s }
func fp(f float64) *float64 { return &f }

func TestFormatDuration(t *testing.T) {
	cases := map[float64]string{
		0: "0s", 999: "0s", 1000: "1s", 59999: "59s", 60000: "1m 0s", 65000: "1m 5s",
		3599000: "59m 59s", 3600000: "1h 0m 0s", 3725000: "1h 2m 5s", 90061000: "25h 1m 1s",
	}
	for in, want := range cases {
		if got := FormatDuration(in); got != want {
			t.Errorf("FormatDuration(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestEscapeXML(t *testing.T) {
	if got := EscapeXML(`a&b<c>d"e'f`); got != "a&amp;b&lt;c&gt;d&quot;e&apos;f" {
		t.Errorf("EscapeXML = %q", got)
	}
}

func TestCDATASplitsTerminator(t *testing.T) {
	got := cdata("x]]>y")
	if strings.Count(got, "]]>") != 2 || !strings.HasPrefix(got, "<![CDATA[") {
		t.Errorf("cdata did not split the terminator: %q", got)
	}
}

func TestNodesXMLOmitsNullDuration(t *testing.T) {
	nodes := []jenkins.BuildNode{
		{ID: "1", DisplayName: "a", State: sp("FINISHED"), Result: sp("SUCCESS"), StartTime: sp("t"), DurationInMillis: fp(12)},
		{ID: "2", DisplayName: "b"},
		{ID: "3", DisplayName: "c", DurationInMillis: fp(0), Result: sp("")},
	}
	x := NodesXML(nodes)
	for _, want := range []string{`<nodes count="3">`, "<state>UNKNOWN</state>", "<durationInMillis>12</durationInMillis>", "<durationInMillis>0</durationInMillis>"} {
		if !strings.Contains(x, want) {
			t.Errorf("missing %q in\n%s", want, x)
		}
	}
	if strings.Contains(x, "null") || strings.Count(x, "<result>") != 1 {
		t.Errorf("unexpected null or empty result in\n%s", x)
	}
}

func TestGroupByBuildKeepsOrderAndLastSegment(t *testing.T) {
	f := func(pipe string, n int, id string) jenkins.FailureReport {
		return jenkins.FailureReport{Pipeline: pipe, BuildNumber: n, NodeID: id}
	}
	groups := GroupByBuild([]jenkins.FailureReport{
		f("pipelines/A/b", 2, "1"), f("pipelines/A/c", 1, "2"), f("pipelines/A/b", 2, "3"), f("pipelines/A/b", 3, "4"),
	})
	if len(groups) != 3 {
		t.Fatalf("groups = %d, want 3", len(groups))
	}
	if groups[0].Pipeline != "b" || groups[0].BuildNumber != "2" || len(groups[0].Failures) != 2 || groups[1].Pipeline != "c" || groups[2].BuildNumber != "3" {
		t.Errorf("groups = %+v", groups)
	}
	if got := GroupByBuild(nil); len(got) != 0 {
		t.Errorf("empty input groups = %v", got)
	}
}

func TestFailuresXMLModes(t *testing.T) {
	out := "line]]>end"
	fs := []jenkins.FailureReport{{Pipeline: "pipelines/A/b", BuildNumber: 5, NodeID: "9", DisplayName: "n&m", Result: "FAILURE", URL: "u", ConsoleOutput: &out}}
	cases := []struct {
		opts FailuresXMLOptions
		want []string
	}{
		{FailuresXMLOptions{}, []string{`mode="full"`, "<analysisMethod>full</analysisMethod>"}},
		{FailuresXMLOptions{Smart: true}, []string{`mode="smart"`, "<smartMode>true</smartMode>"}},
		{FailuresXMLOptions{Smart: true, Tail: 5}, []string{`mode="smart"`, "<tailLines>5</tailLines>"}},
		{FailuresXMLOptions{Tail: 5, Grep: "x"}, []string{`mode="tail"`, "<tailLines>5</tailLines>"}},
		{FailuresXMLOptions{Grep: "a<b"}, []string{`mode="grep"`, "<grepPattern>a&lt;b</grepPattern>"}},
	}
	for _, c := range cases {
		x := FailuresXML(fs, c.opts)
		for _, w := range append(c.want, "<displayName>n&amp;m</displayName>", "<totalFailures>1</totalFailures>", "line]]]]><![CDATA[>end") {
			if !strings.Contains(x, w) {
				t.Errorf("%+v: missing %q in\n%s", c.opts, w, x)
			}
		}
	}
}

func TestJSONHelpers(t *testing.T) {
	if got := FailuresJSON(nil); got != "[]" {
		t.Errorf("FailuresJSON(nil) = %q", got)
	}
	if got := NodesJSON(nil); got != "[]" {
		t.Errorf("NodesJSON(nil) = %q", got)
	}
	if got := BuildsJSON(nil); got != "[]" {
		t.Errorf("BuildsJSON(nil) = %q", got)
	}
	got := JSON(map[string]string{"k": "<&>"})
	if got != "{\n  \"k\": \"<&>\"\n}" {
		t.Errorf("JSON = %q", got)
	}
	empty := BuildsJSON([]jenkins.BuildSummary{{ID: "1"}})
	if !strings.Contains(empty, `"changeSet": []`) || !strings.Contains(empty, `"causes": []`) || !strings.Contains(empty, `"result": null`) {
		t.Errorf("BuildsJSON defaults:\n%s", empty)
	}
	n := NodesJSON([]jenkins.BuildNode{{ID: "1", DisplayName: "x"}})
	if !strings.Contains(n, `"state": "UNKNOWN"`) || !strings.Contains(n, `"durationInMillis": null`) {
		t.Errorf("NodesJSON defaults:\n%s", n)
	}
}

func TestActionOutputs(t *testing.T) {
	if got := ActionXML(ActionResult{Status: "ok", Action: "stop"}); got != xmlHeader+"\n"+`<result status="ok" action="stop"/>` {
		t.Errorf("ok XML = %q", got)
	}
	e := ActionXML(ActionResult{Status: "error", Action: "stop", Message: "a<b"})
	if !strings.Contains(e, "<message>a&lt;b</message>") {
		t.Errorf("error XML = %q", e)
	}
	j := JSON(ActionResult{Status: "error", Action: "stop", Message: "m", URL: "u", Cause: "c"})
	if !strings.Contains(j, `"url": "u"`) || !strings.Contains(j, `"cause": "c"`) {
		t.Errorf("error JSON = %q", j)
	}
	if strings.Contains(JSON(ActionResult{Status: "ok", Action: "stop"}), "message") {
		t.Error("ok JSON must not carry a message")
	}
}

func TestFailuresText(t *testing.T) {
	s := Styler{}
	if got := FailuresText(s, nil, false); !strings.HasPrefix(got, "No failures found!") {
		t.Errorf("empty = %q", got)
	}
	out := "a\nb"
	text := FailuresText(s, []jenkins.FailureReport{{Pipeline: "pipelines/A/b", BuildNumber: 5, NodeID: "9", DisplayName: "Tests", URL: "http://u", ConsoleOutput: &out}}, true)
	for _, want := range []string{"For build b/5:", "✗ Tests (FAILURE)", "     http://u", "     --- Console Output ---", "     a\n     b", "     --- End Output ---"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(FailuresText(s, []jenkins.FailureReport{{Pipeline: "p/x", BuildNumber: 1, ConsoleOutput: &out}}, false), "Console Output") {
		t.Error("console must be hidden when includeFull is false")
	}
}

func TestStyler(t *testing.T) {
	off := Styler{}
	if off.Red("x") != "x" {
		t.Error("disabled styler must not color")
	}
	on := Styler{Enabled: true}
	if on.Red("x") != "\x1b[31mx\x1b[0m" || on.Bold("x") != "\x1b[1mx\x1b[0m" || on.Gray("x") != "\x1b[90mx\x1b[0m" {
		t.Error("enabled styler codes wrong")
	}
	if on.Colored(sp("SUCCESS"), "x") != on.Green("x") || on.Colored(sp("FAILURE"), "x") != on.Red("x") ||
		on.Colored(sp("UNSTABLE"), "x") != on.Yellow("x") || on.Colored(nil, "x") != on.Gray("x") || on.Colored(sp("ABORTED"), "x") != on.Gray("x") {
		t.Error("Colored mapping wrong")
	}
	if on.Cyan("x") != "\x1b[36mx\x1b[0m" {
		t.Error("cyan wrong")
	}
}

func TestNewStylerHonorsNoColorAndNonTTY(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if NewStyler(os.Stdout).Enabled {
		t.Error("NO_COLOR must disable color")
	}
	t.Setenv("NO_COLOR", "")
	f, err := os.CreateTemp(t.TempDir(), "x")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if NewStyler(f).Enabled || NewStyler(&strings.Builder{}).Enabled {
		t.Error("non-terminals must not get color")
	}
}

func TestStatusIcon(t *testing.T) {
	cases := map[string]string{"SUCCESS": IconSuccess, "FAILURE": IconFailure, "UNSTABLE": IconWarning, "ABORTED": IconUnknown}
	for in, want := range cases {
		if got := StatusIcon(sp(in)); got != want {
			t.Errorf("StatusIcon(%s) = %q", in, got)
		}
	}
	if StatusIcon(nil) != IconUnknown {
		t.Error("nil result should be unknown")
	}
}

func TestXMLStripsCharactersXMLCannotCarry(t *testing.T) {
	log := "\x1b[31mred\x1b[0m text\x1b]0;title\x07 bell\x07 nul\x00 ok\ttab\nline\r\nbad\xff"
	got := sanitizeXML(log)
	if got != "red text bell nul ok\ttab\nline\r\nbad�" {
		t.Errorf("sanitizeXML = %q", got)
	}
	out := log
	fs := []jenkins.FailureReport{{Pipeline: "p/x", BuildNumber: 1, DisplayName: "n\x1b[1m", ConsoleOutput: &out}}
	x := FailuresXML(fs, FailuresXMLOptions{})
	if strings.ContainsAny(x, "\x1b\x00\x07") {
		t.Errorf("XML still has control characters: %q", x)
	}
	if !strings.Contains(BuildsXML([]jenkins.BuildSummary{{ID: "1", ChangeSet: []struct {
		CommitID string `json:"commitId"`
		Msg      string `json:"msg"`
	}{{CommitID: "c", Msg: "m\x1b[0m\x00"}}}}), "<![CDATA[m]]>") {
		t.Error("commit message was not sanitized")
	}
}

func TestActionXMLCarriesVerboseFields(t *testing.T) {
	x := ActionXML(ActionResult{Status: "error", Action: "stop", Message: "m", URL: "http://u?a=1&b=2", Cause: "c<d"})
	for _, want := range []string{"<url>http://u?a=1&amp;b=2</url>", "<cause>c&lt;d</cause>"} {
		if !strings.Contains(x, want) {
			t.Errorf("missing %q in\n%s", want, x)
		}
	}
	if strings.Contains(ActionXML(ActionResult{Status: "error", Action: "stop", Message: "m"}), "<url>") {
		t.Error("url element should be omitted when empty")
	}
}

func TestUnescapeLineSeparators(t *testing.T) {
	bs, ls, ps := string(rune(92)), string(rune(0x2028)), string(rune(0x2029))
	esc2028, esc2029 := bs+"u2028", bs+"u2029"
	cases := []struct{ in, want string }{
		{"plain", "plain"},
		{"a" + esc2028 + "b", "a" + ls + "b"},
		{"a" + esc2029 + "b", "a" + ps + "b"},
		{"a" + bs + bs + "u2028b", "a" + bs + bs + "u2028b"},
		{bs + bs + bs + "u2028", bs + bs + ls},
		{"trailing" + bs, "trailing" + bs},
		{esc2028 + esc2029 + bs + "u0041", ls + ps + bs + "u0041"},
		{"quote " + bs + `" ` + esc2028 + " end", "quote " + bs + `" ` + ls + " end"},
	}
	for _, c := range cases {
		if got := unescapeLineSeparators(c.in); got != c.want {
			t.Errorf("unescapeLineSeparators(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCleanLineAndText(t *testing.T) {
	if got := CleanLine("a\x1b[2J\x1b]0;t\x07b\n\tc\r\nd"); got != "ab c d" {
		t.Errorf("CleanLine = %q", got)
	}
	if got := CleanText("a\x1b[31mb\r\nc\td\x00"); got != "ab\nc\td" {
		t.Errorf("CleanText = %q", got)
	}
}

func FuzzCleanOutputsAreTerminalAndXMLSafe(f *testing.F) {
	for _, s := range []string{"plain", "\x1b[31mred\x1b[0m", "\x1b]0;title\x07", "a\r\nb\tc", "\xff\xfe", "\x00\x01", " "} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		for name, out := range map[string]string{"line": CleanLine(in), "text": CleanText(in), "xml": sanitizeXML(in)} {
			for _, r := range out {
				if r == 0x1b || r == 0x7f || (r < 0x20 && r != '\n' && r != '\t' && r != '\r') {
					t.Fatalf("%s(%q) kept control character %q", name, in, r)
				}
			}
		}
		if strings.ContainsAny(CleanLine(in), "\r\n\t") {
			t.Fatalf("CleanLine(%q) is not a single line", in)
		}
	})
}
