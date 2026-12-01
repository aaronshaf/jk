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

// The corpus was recorded from the v0.x TypeScript implementation, so this test
// pins Go to the legacy parser.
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
		"Team Apps":     "Team%20Apps",
		"a&b=c+d":       "a%26b%3Dc%2Bd",
		"safe-_.!~*'()": "safe-_.!~*'()",
		"caf\u00e9":     "caf%C3%A9",
		"Tests & Lint":  "Tests%20%26%20Lint",
		"a/b?c#d":       "a%2Fb%3Fc%23d",
		"":              "",
	}
	for in, want := range cases {
		if got := EncodeURIComponent(in); got != want {
			t.Errorf("EncodeURIComponent(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAPIPaths(t *testing.T) {
	info := PipelineInfo{Path: "pipelines/Team Apps/sample_job", BuildNumber: 43}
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
		"stop 2":    ClassicStopPath(PipelineInfo{Path: "pipelines/MyProject/feature/my branch", BuildNumber: 99}),
		"restart 2": ClassicRestartStagePath(PipelineInfo{Path: "pipelines/MyProject/main", BuildNumber: 1234}, "JavaScript Tests"),
	}
	want := map[string]string{
		"nodes":     "/blue/rest/organizations/jenkins/pipelines/Team%20Apps/sample_job/runs/43/nodes/",
		"console":   "/blue/rest/organizations/jenkins/pipelines/Team%20Apps/sample_job/runs/43/nodes/12/log/",
		"replay":    "/blue/rest/organizations/jenkins/pipelines/Team%20Apps/sample_job/runs/43/replay/",
		"stop":      "/job/Team%20Apps/job/sample_job/43/stop",
		"restart":   "/job/Team%20Apps/job/sample_job/43/restart/restartPipeline?stageName=JavaScript%20Tests%20%26%20Lint",
		"runs":      "/blue/rest/organizations/jenkins/pipelines/Team%20Apps/sample_job/runs/?limit=10",
		"web":       "https://j.example.com/blue/organizations/jenkins/pipelines/Team%20Apps/sample_job/detail/sample_job/43/",
		"node web":  "https://j.example.com/blue/organizations/jenkins/pipelines/Team%20Apps/sample_job/detail/sample_job/43/pipeline/9",
		"simple":    "/blue/rest/organizations/jenkins/pipelines/MyProject/main/runs/1/nodes/",
		"stop 2":    "/job/MyProject/job/feature/job/my%20branch/99/stop",
		"restart 2": "/job/MyProject/job/main/1234/restart/restartPipeline?stageName=JavaScript%20Tests",
	}
	for k, got := range cases {
		if got != want[k] {
			t.Errorf("%s:\n got %s\nwant %s", k, got, want[k])
		}
	}
}

func TestBlueOceanURLsWithEncodedFolderSeparators(t *testing.T) {
	type want struct {
		path string
		n    int
		node string
	}
	cases := map[string]want{
		"https://j.example.com/blue/organizations/jenkins/MyProject%2Fmain/detail/main/154928/pipeline/534":       {"pipelines/MyProject/main", 154928, "534"},
		"https://j.example.com/blue/organizations/jenkins/Team%20Apps%2Fsample_job/detail/sample_job/43/pipeline": {"pipelines/Team Apps/sample_job", 43, ""},
		"https://j.example.com/blue/organizations/jenkins/A%2FB%2FC/detail/C/7/":                                  {"pipelines/A/B/C", 7, ""},
		"https://j.example.com/blue/organizations/jenkins/A%2fb/detail/b/8/artifacts":                             {"pipelines/A/b", 8, ""},
		"https://j.example.com/blue/organizations/jenkins/Folder%2Fmulti/detail/feature%2Fx/12/pipeline/3":        {"pipelines/Folder/multi/feature%2Fx", 12, "3"},
		"https://j.example.com/blue/organizations/jenkins/Folder%2Fmulti/detail/main/9":                           {"pipelines/Folder/multi/main", 9, ""},
		"https://j.example.com/blue/organizations/jenkins/solo/detail/solo/5/pipeline":                            {"pipelines/solo", 5, ""},
	}
	for u, w := range cases {
		info, err := ParseLocator(u)
		if err != nil || info.Path != w.path || info.BuildNumber != w.n {
			t.Errorf("ParseLocator(%q) = %+v, %v; want %s #%d", u, info, err, w.path, w.n)
		}
		if w.node != "" {
			ni, id, err := ParseNodeURL(u)
			if err != nil || ni.Path != w.path || ni.BuildNumber != w.n || id != w.node {
				t.Errorf("ParseNodeURL(%q) = %+v %q, %v", u, ni, id, err)
			}
		}
	}

	// A multibranch branch maps to the same classic path Jenkins uses in /job/ URLs.
	info, _ := ParseLocator("https://j/blue/organizations/jenkins/Folder%2Fmulti/detail/feature%2Fx/12/pipeline")
	if got := ClassicStopPath(info); got != "/job/Folder/job/multi/job/feature%252Fx/12/stop" {
		t.Errorf("classic path = %s", got)
	}
	viaClassic, _ := ParseLocator("https://j/job/Folder/job/multi/job/feature%252Fx/12/")
	if viaClassic != info {
		t.Errorf("blue ocean %+v and classic %+v URLs should agree", info, viaClassic)
	}
}

func TestBlueOceanJobURLs(t *testing.T) {
	for _, u := range []string{
		"https://j/blue/organizations/jenkins/Folder%2Fjob/activity",
		"https://j/blue/organizations/jenkins/Folder%2Fjob/activity/",
		"https://j/blue/organizations/jenkins/Folder%2Fjob/branches",
		"https://j/blue/organizations/jenkins/Folder%2Fjob/pr",
		"https://j/blue/organizations/jenkins/Folder%2Fjob/",
		"https://j/blue/organizations/jenkins/Folder%2Fjob",
	} {
		job, err := ParseJobLocator(u)
		if err != nil || job.Path != "pipelines/Folder/job" {
			t.Errorf("ParseJobLocator(%q) = %+v, %v", u, job, err)
		}
	}
}

func TestBlueOceanURLsRejectTraversalAndBadEscapes(t *testing.T) {
	for _, u := range []string{
		"https://j/blue/organizations/jenkins/%2e%2e%2Fx/detail/x/1/pipeline",
		"https://j/blue/organizations/jenkins/A%2F..%2FB/detail/B/1/",
		"https://j/blue/organizations/jenkins/A%2F%2e/detail/x/1/",
		"https://j/blue/organizations/jenkins/A%ZZ/detail/A/1/",
		"https://j/blue/organizations/jenkins/A/detail/%ZZ/1/",
		"https://j/blue/organizations/jenkins/A%3BB/detail/B/1/",
		"https://j/blue/organizations/jenkins/A%00B/detail/B/1/",
	} {
		if info, err := ParseLocator(u); err == nil {
			t.Errorf("ParseLocator(%q) = %+v, want an error", u, info)
		}
	}
	// The classic /job/ forms keep working.
	if _, err := ParseLocator("https://j/job/A/job/B/3/"); err != nil {
		t.Error(err)
	}
}
