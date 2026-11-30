package jenkins

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
)

type corpusEntry struct {
	Input string `json:"input"`
	Build struct {
		OK    bool `json:"ok"`
		Value struct {
			Path        string `json:"path"`
			BuildNumber int    `json:"buildNumber"`
		} `json:"value"`
	} `json:"build"`
	Job struct {
		OK    bool `json:"ok"`
		Value struct {
			Path string `json:"path"`
		} `json:"value"`
	} `json:"job"`
	Node struct {
		OK    bool `json:"ok"`
		Value struct {
			PipelineInfo struct {
				Path        string `json:"path"`
				BuildNumber int    `json:"buildNumber"`
			} `json:"pipelineInfo"`
			NodeID string `json:"nodeId"`
		} `json:"value"`
	} `json:"node"`
}

// The corpus is produced by scripts/gen-locator-corpus.ts from the TypeScript
// implementation, so this test pins Go to the legacy parser.
func TestLocatorCorpusMatchesTypeScript(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/locator_corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus []corpusEntry
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus) < 30 {
		t.Fatalf("corpus too small: %d", len(corpus))
	}
	for _, e := range corpus {
		t.Run(e.Input, func(t *testing.T) {
			got, err := ParseLocator(e.Input)
			if (err == nil) != e.Build.OK {
				t.Fatalf("ParseLocator ok=%v, want %v (err=%v)", err == nil, e.Build.OK, err)
			}
			if err == nil && (got.Path != e.Build.Value.Path || got.BuildNumber != e.Build.Value.BuildNumber) {
				t.Errorf("ParseLocator = %+v, want %+v", got, e.Build.Value)
			}

			job, err := ParseJobLocator(e.Input)
			if (err == nil) != e.Job.OK {
				t.Fatalf("ParseJobLocator ok=%v, want %v (err=%v)", err == nil, e.Job.OK, err)
			}
			if err == nil && job.Path != e.Job.Value.Path {
				t.Errorf("ParseJobLocator = %q, want %q", job.Path, e.Job.Value.Path)
			}

			info, id, err := ParseNodeURL(e.Input)
			if (err == nil) != e.Node.OK {
				t.Fatalf("ParseNodeURL ok=%v, want %v (err=%v)", err == nil, e.Node.OK, err)
			}
			if err == nil && (info.Path != e.Node.Value.PipelineInfo.Path || info.BuildNumber != e.Node.Value.PipelineInfo.BuildNumber || id != e.Node.Value.NodeID) {
				t.Errorf("ParseNodeURL = %+v %q, want %+v", info, id, e.Node.Value)
			}
		})
	}
}

func TestLocatorErrorsAreUsageErrors(t *testing.T) {
	for _, in := range []string{"", "nope", "pipelines/../x/1", "https://j/job/a%2Fb/1/"} {
		_, err := ParseLocator(in)
		ae, ok := apperr.As(err)
		if !ok || ae.Kind != apperr.KindUsage || apperr.ExitCode(err) != apperr.ExitUsage {
			t.Errorf("ParseLocator(%q) error = %v, want usage error", in, err)
		}
	}
}

func TestEncodeURIComponentMatchesJavaScript(t *testing.T) {
	cases := map[string]string{
		"App Fundamentals": "App%20Fundamentals",
		"a&b=c+d":          "a%26b%3Dc%2Bd",
		"safe-_.!~*'()":    "safe-_.!~*'()",
		"caf\u00e9":        "caf%C3%A9",
		"Tests & Lint":     "Tests%20%26%20Lint",
		"a/b?c#d":          "a%2Fb%3Fc%23d",
		"":                 "",
	}
	for in, want := range cases {
		if got := EncodeURIComponent(in); got != want {
			t.Errorf("EncodeURIComponent(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAPIPaths(t *testing.T) {
	info := PipelineInfo{Path: "pipelines/App Fundamentals/sentry-inst_jobs", BuildNumber: 43}
	cases := map[string]string{
		"nodes":     NodesAPIPath(info),
		"console":   NodeConsoleAPIPath(info, "12"),
		"replay":    ReplayPath(info),
		"stop":      ClassicStopPath(info),
		"restart":   ClassicRestartStagePath(info, "JavaScript Tests & Lint"),
		"runs":      RunsAPIPath(JobInfo{Path: info.Path}, 10),
		"web":       BuildWebURL("https://j.example.com/", info),
		"node web":  NodeWebURL("https://j.example.com", info, "9"),
		"simple":    NodesAPIPath(PipelineInfo{Path: "pipelines/MyProject/main", BuildNumber: 1}),
		"stop 2":    ClassicStopPath(PipelineInfo{Path: "pipelines/Canvas/feature/my branch", BuildNumber: 99}),
		"restart 2": ClassicRestartStagePath(PipelineInfo{Path: "pipelines/Canvas/main", BuildNumber: 1234}, "JavaScript Tests"),
	}
	want := map[string]string{
		"nodes":     "/blue/rest/organizations/jenkins/pipelines/App%20Fundamentals/sentry-inst_jobs/runs/43/nodes/",
		"console":   "/blue/rest/organizations/jenkins/pipelines/App%20Fundamentals/sentry-inst_jobs/runs/43/nodes/12/log/",
		"replay":    "/blue/rest/organizations/jenkins/pipelines/App%20Fundamentals/sentry-inst_jobs/runs/43/replay/",
		"stop":      "/job/App%20Fundamentals/job/sentry-inst_jobs/43/stop",
		"restart":   "/job/App%20Fundamentals/job/sentry-inst_jobs/43/restart/restartPipeline?stageName=JavaScript%20Tests%20%26%20Lint",
		"runs":      "/blue/rest/organizations/jenkins/pipelines/App%20Fundamentals/sentry-inst_jobs/runs/?limit=10",
		"web":       "https://j.example.com/blue/organizations/jenkins/pipelines/App%20Fundamentals/sentry-inst_jobs/detail/sentry-inst_jobs/43/",
		"node web":  "https://j.example.com/blue/organizations/jenkins/pipelines/App%20Fundamentals/sentry-inst_jobs/detail/sentry-inst_jobs/43/pipeline/9",
		"simple":    "/blue/rest/organizations/jenkins/pipelines/MyProject/main/runs/1/nodes/",
		"stop 2":    "/job/Canvas/job/feature/job/my%20branch/99/stop",
		"restart 2": "/job/Canvas/job/main/1234/restart/restartPipeline?stageName=JavaScript%20Tests",
	}
	for k, got := range cases {
		if got != want[k] {
			t.Errorf("%s:\n got %s\nwant %s", k, got, want[k])
		}
	}
}
