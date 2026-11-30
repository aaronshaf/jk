package output

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/aaronshaf/jk/internal/jenkins"
)

// JSON marshals v with 2-space indentation and no HTML escaping, matching the
// previous TypeScript implementation.
func JSON(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return "null"
	}
	return unescapeLineSeparators(string(bytes.TrimRight(buf.Bytes(), "\n")))
}

// unescapeLineSeparators turns the \u2028 and \u2029 escapes Go always emits
// back into raw characters, as JavaScript's JSON.stringify prints them.
func unescapeLineSeparators(s string) string {
	if !strings.Contains(s, `\u202`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		if strings.HasPrefix(s[i:], `\u2028`) {
			b.WriteString("\u2028")
			i += 5
		} else if strings.HasPrefix(s[i:], `\u2029`) {
			b.WriteString("\u2029")
			i += 5
		} else {
			b.WriteByte(s[i])
			b.WriteByte(s[i+1])
			i++
		}
	}
	return b.String()
}

type nodeJSON struct {
	ID               string   `json:"id"`
	DisplayName      string   `json:"displayName"`
	State            string   `json:"state"`
	Result           *string  `json:"result"`
	StartTime        *string  `json:"startTime"`
	DurationInMillis *float64 `json:"durationInMillis"`
}

// NodesJSON renders build nodes.
func NodesJSON(nodes []jenkins.BuildNode) string {
	out := make([]nodeJSON, 0, len(nodes))
	for _, n := range nodes {
		state := "UNKNOWN"
		if n.State != nil {
			state = *n.State
		}
		out = append(out, nodeJSON{n.ID, n.DisplayName, state, n.Result, n.StartTime, n.DurationInMillis})
	}
	return JSON(out)
}

type changeJSON struct {
	CommitID string `json:"commitId"`
	Message  string `json:"message"`
}

type buildJSON struct {
	ID               string       `json:"id"`
	Result           *string      `json:"result"`
	State            *string      `json:"state"`
	StartTime        *string      `json:"startTime"`
	DurationInMillis *float64     `json:"durationInMillis"`
	RunSummary       *string      `json:"runSummary"`
	URL              string       `json:"url"`
	ChangeSet        []changeJSON `json:"changeSet"`
	Causes           []string     `json:"causes"`
}

// BuildsJSON renders a run list.
func BuildsJSON(builds []jenkins.BuildSummary) string {
	out := make([]buildJSON, 0, len(builds))
	for _, b := range builds {
		changes := make([]changeJSON, 0, len(b.ChangeSet))
		for _, c := range b.ChangeSet {
			changes = append(changes, changeJSON{c.CommitID, c.Msg})
		}
		causes := make([]string, 0, len(b.Causes))
		for _, c := range b.Causes {
			causes = append(causes, c.ShortDescription)
		}
		out = append(out, buildJSON{b.ID, b.Result, b.State, b.StartTime, b.DurationInMillis, b.RunSummary, b.Links.Self.Href, changes, causes})
	}
	return JSON(out)
}

// FailuresJSON renders failure reports.
func FailuresJSON(failures []jenkins.FailureReport) string {
	if failures == nil {
		failures = []jenkins.FailureReport{}
	}
	return JSON(failures)
}

// ActionResult is the JSON payload of stop and retrigger.
type ActionResult struct {
	Status  string `json:"status"`
	Action  string `json:"action"`
	Message string `json:"message,omitempty"`
	URL     string `json:"url,omitempty"`
	Cause   string `json:"cause,omitempty"`
}
