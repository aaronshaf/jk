package output

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/jenkins"
)

func TestCov100_JSONAndXML(t *testing.T) {
	state := "FINISHED"
	result := "SUCCESS"

	nodesOut := NodesJSON([]jenkins.BuildNode{{
		ID:          "1",
		DisplayName: "Build",
		State:       &state,
		Result:      &result,
	}})
	if !strings.Contains(nodesOut, `"state": "FINISHED"`) {
		t.Fatalf("unexpected NodesJSON: %s", nodesOut)
	}

	var b jenkins.BuildSummary
	if err := json.Unmarshal([]byte(`{
		"id": "42",
		"result": "SUCCESS",
		"state": "FINISHED",
		"startTime": "2026-01-01T00:00:00.000+0000",
		"durationInMillis": 1234,
		"_links": {"self": {"href": "/blue/rest/organizations/jenkins/pipelines/app/runs/42/"}},
		"changeSet": [{"commitId": "abc", "msg": "fix bug"}],
		"causes": [{"shortDescription": "Started by user"}]
	}`), &b); err != nil {
		t.Fatal(err)
	}
	builds := []jenkins.BuildSummary{b}

	buildsJSON := BuildsJSON(builds)
	if !strings.Contains(buildsJSON, `"commitId": "abc"`) || !strings.Contains(buildsJSON, `"Started by user"`) {
		t.Fatalf("unexpected BuildsJSON: %s", buildsJSON)
	}

	buildsXML := BuildsXML(builds)
	for _, want := range []string{"<result>SUCCESS</result>", "<startTime>", "<durationInMillis>1234</durationInMillis>"} {
		if !strings.Contains(buildsXML, want) {
			t.Fatalf("BuildsXML missing %q:\n%s", want, buildsXML)
		}
	}
}

func TestCov100_GenericXML(t *testing.T) {
	orig := jsonUnmarshal
	t.Cleanup(func() { jsonUnmarshal = orig })
	jsonUnmarshal = func([]byte, any) error {
		return errors.New("unmarshal boom")
	}
	if got := GenericXML("root", "", "hello"); !strings.Contains(got, "<root/>") {
		t.Fatalf("expected fallback root on unmarshal error, got %s", got)
	}
	jsonUnmarshal = orig

	if got := GenericXML("root", "", []string{"x"}); !strings.Contains(got, "<item>x</item>") {
		t.Fatalf("expected default item tag, got %s", got)
	}

	var lines []string
	renderXMLValue(&lines, "num", "item", 42, 0)
	if len(lines) != 1 || lines[0] != "<num>42</num>" {
		t.Fatalf("unexpected default renderXMLValue: %v", lines)
	}
}
