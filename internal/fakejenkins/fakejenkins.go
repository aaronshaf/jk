// Package fakejenkins is an in-memory Jenkins used by tests. It serves
// synthetic data only.
package fakejenkins

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

// Credentials the fake server accepts.
const (
	Username = "tester"
	Token    = "synthetic-token"
)

// Server is a fake Jenkins. Posts records every accepted POST path.
type Server struct {
	*httptest.Server
	mu     sync.Mutex
	posts  []string
	agents []string
	// Runs overrides the runs list served for any job when non-nil.
	Runs func(path string, limit string) (int, string)
}

// UserAgents returns the User-Agent of every authenticated request so far.
func (s *Server) UserAgents() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.agents...)
}

// Posts returns the POST paths accepted so far.
func (s *Server) Posts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.posts...)
}

const nodes10 = `[
  {"id":"5","displayName":"Build","result":"SUCCESS","state":"FINISHED","startTime":"2026-01-02T03:04:05.000+0000","durationInMillis":65000,"actions":[]},
  {"id":"6","displayName":"Tests & <Lint>","result":"FAILURE","state":"FINISHED","startTime":"2026-01-02T03:05:10.000+0000","durationInMillis":3725000,"actions":[{"link":{"href":"/blue/rest/organizations/jenkins/pipelines/Proj/pipelines/sub/runs/3/"}},{"link":{"href":"/blue/rest/organizations/jenkins/pipelines/Proj/pipelines/gone/runs/1/"}},{}]},
  {"id":"7","displayName":"Flaky","result":"UNSTABLE","state":"FINISHED","startTime":null,"durationInMillis":0,"actions":[]},
  {"id":"8","displayName":"Deploy","result":null,"state":"RUNNING","actions":[]}
]`

const nodesSub3 = `[
  {"id":"9","displayName":"Sub Failure","result":"FAILURE","state":"FINISHED","durationInMillis":1000,"actions":[{"link":{"href":"/blue/rest/organizations/jenkins/pipelines/Proj/pipelines/main/runs/10/"}}]}
]`

const nodesGreen = `[{"id":"2","displayName":"All Good","result":"SUCCESS","state":"FINISHED","durationInMillis":2000,"actions":[]}]`

const nodesSpaced = `[{"id":"3","displayName":"Spaced Failure","result":"FAILURE","state":"FINISHED","durationInMillis":500,"actions":[]}]`

// Console is the log served for node 6 of Proj/main #10.
var Console = strings.Join([]string{
	"Started by user tester",
	"compiling",
	"ERROR: widget exploded",
	"doing things",
	"Fatal: cannot continue",
	"finishing",
	"ERROR: widget exploded",
	"done",
}, "\n")

const runs = `[
  {"id":"12","result":"FAILURE","state":"FINISHED","startTime":"2026-01-02T03:04:05.000+0000","durationInMillis":125000,"runSummary":"broken","_links":{"self":{"href":"/blue/rest/organizations/jenkins/pipelines/Proj/pipelines/main/runs/12/"}},"changeSet":[{"commitId":"abcdef1234567","msg":"Fix the thing & more <b>"}],"causes":[{"shortDescription":"Started by user tester"}]},
  {"id":"11","result":"SUCCESS","state":"FINISHED","startTime":"2026-01-01T03:04:05.000+0000","durationInMillis":0,"runSummary":null,"_links":{"self":{"href":"/blue/rest/organizations/jenkins/pipelines/Proj/pipelines/main/runs/11/"}}},
  {"id":"10","result":null,"state":"RUNNING","_links":{"self":{"href":"/blue/rest/organizations/jenkins/pipelines/Proj/pipelines/main/runs/10/"}}}
]`

// New starts a fake Jenkins.
func New() *Server {
	s := &Server{}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	return s
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	user, token, ok := r.BasicAuth()
	if !ok || user != Username || token != Token {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	s.agents = append(s.agents, r.UserAgent())
	s.mu.Unlock()
	p := r.URL.Path
	const blue = "/blue/rest/organizations/jenkins/"

	if r.Method == http.MethodPost {
		s.post(w, r, p)
		return
	}
	switch p {
	case "/api/json":
		w.Header().Set("X-Jenkins", "2.440.1")
		writeJSON(w, `{"mode":"NORMAL"}`)
	case "/me/api/json":
		writeJSON(w, `{"id":"tester","fullName":"Test User"}`)
	case blue:
		writeJSON(w, `[]`)
	case blue + "pipelines/Proj/main/runs/10/nodes/":
		writeJSON(w, nodes10)
	case blue + "pipelines/Proj/sub/runs/3/nodes/":
		writeJSON(w, nodesSub3)
	case blue + "pipelines/Proj/main/runs/12/nodes/":
		writeJSON(w, `[{"id":"20","displayName":"Unit Tests","result":"FAILURE","state":"FINISHED","durationInMillis":1000,"actions":[]}]`)
	case blue + "pipelines/Proj/main/runs/12/nodes/20/log/":
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("running\nERROR: assertion failed in widget_spec\nbye"))
	case blue + "pipelines/Proj/green/runs/1/nodes/":
		writeJSON(w, nodesGreen)
	case blue + "pipelines/Team Apps/sample_job/runs/43/nodes/":
		writeJSON(w, nodesSpaced)
	case blue + "pipelines/Proj/main/runs/10/nodes/6/log/":
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(Console))
	case blue + "pipelines/Proj/sub/runs/3/nodes/9/log/":
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("sub build log\nERROR: sub failed"))
	case blue + "pipelines/Proj/main/runs/":
		if s.Runs != nil {
			code, body := s.Runs(p, r.URL.Query().Get("limit"))
			w.WriteHeader(code)
			_, _ = w.Write([]byte(body))
			return
		}
		writeJSON(w, runs)
	case blue + "pipelines/Proj/empty/runs/":
		writeJSON(w, "[]")
	case blue + "pipelines/Proj/badjson/runs/":
		writeJSON(w, `{"not":"an array"}`)
	case blue + "pipelines/Proj/boom/runs/5/nodes/":
		http.Error(w, "boom", http.StatusInternalServerError)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) post(w http.ResponseWriter, r *http.Request, p string) {
	switch {
	case strings.HasSuffix(p, "/stop") && strings.HasPrefix(p, "/job/Proj/job/main/"):
		s.record(p)
		w.Header().Set("Location", "/job/Proj/job/main/10/")
		w.WriteHeader(http.StatusFound)
	case strings.HasSuffix(p, "/replay/") && strings.Contains(p, "pipelines/Proj/main/runs/10"):
		s.record(p)
		w.WriteHeader(http.StatusOK)
	case strings.HasPrefix(p, "/job/Proj/job/main/10/restart/restartPipeline"):
		s.record(p)
		w.WriteHeader(http.StatusOK)
	case strings.HasPrefix(p, "/job/Proj/job/loginwall/"):
		w.Header().Set("Location", "https://jenkins.example.com/login?from=%2F")
		w.WriteHeader(http.StatusFound)
	case strings.HasPrefix(p, "/job/Proj/job/readonly/"):
		http.Error(w, "forbidden", http.StatusForbidden)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) record(p string) {
	s.mu.Lock()
	s.posts = append(s.posts, p)
	s.mu.Unlock()
}

func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(body))
}

// ConfigJSON returns a config file body that points at s.
func (s *Server) ConfigJSON() string {
	b, _ := json.MarshalIndent(map[string]any{
		"jenkinsUrl": s.URL,
		"auth":       map[string]string{"type": "direct", "username": Username, "apiToken": Token},
	}, "", "  ")
	return string(b)
}
