package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
	"github.com/aaronshaf/jk/internal/jenkins"
	"github.com/aaronshaf/jk/internal/watch"
)

func TestCov95MCPRunnerAndHelpers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/json":
			w.Header().Set("X-Jenkins", "2.580.3")
			_, _ = io.WriteString(w, `{"mode":"NORMAL","numExecutors":2,"quietingDown":false,"useSecurity":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("NO_COLOR", "1")
	t.Setenv("JENKINS_URL", "")
	t.Setenv("JENKINS_USERNAME", "")
	t.Setenv("JENKINS_API_TOKEN", "")
	t.Setenv("JK_PROFILE", "")
	if err := config.Write(config.New(srv.URL, "admin", "tok")); err != nil {
		t.Fatal(err)
	}

	// Execute a real tools/call through `jk mcp` so the CLI runner closure in mcp.go is exercised.
	mcpIn := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-07-28"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"jenkins_server","arguments":{}}}`,
	}, "\n") + "\n"
	rMCP := jk(t, mcpIn, "mcp", "--read-only", "--poll-interval", "5s")
	rMCP.wantCode(t, apperr.ExitOK)
	rMCP.wantOut(t, `"2.580.3"`)

	// Cover helper edge cases: redactURL, baseHost, errWriter.Fd.
	if got := redactURL("https://jenkins.example.com/job/a?token=secret#frag"); strings.Contains(got, "secret") || strings.Contains(got, "frag") {
		t.Fatalf("redactURL leaked query/fragment: %s", got)
	}
	if got := baseHost("://bad-url"); got != "://bad-url" {
		t.Fatalf("baseHost fallback = %q", got)
	}
	var buf bytes.Buffer
	ew := &errWriter{w: &buf}
	if ew.Fd() != ^uintptr(0) {
		t.Fatalf("expected invalid fd for bytes.Buffer")
	}
	f, err := os.CreateTemp(t.TempDir(), "fd-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	ewFile := &errWriter{w: f}
	if ewFile.Fd() != f.Fd() {
		t.Fatalf("expected file fd passthrough")
	}

	// showHelp fallback for unknown topic
	var helpBuf bytes.Buffer
	(&Env{Stdout: &helpBuf, Stderr: &helpBuf}).showHelp("nonexistent-topic")
	if !strings.Contains(helpBuf.String(), "jk - Modern Jenkins CLI") {
		t.Fatalf("expected general help fallback")
	}

	// checkBlueOcean status branches (200, 404, 403, 500, network error) + checkBuild
	for _, status := range []int{http.StatusOK, http.StatusNotFound, http.StatusForbidden, http.StatusInternalServerError} {
		st := status
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(st)
		}))
		c := jenkins.NewClientWith(ts.URL, "Basic dGVzdA==", ts.Client().Transport)
		rep := &doctorReport{}
		(&Env{Stdout: io.Discard, Stderr: io.Discard}).checkBlueOcean(context.Background(), rep, c)
		if len(rep.Checks) != 1 {
			t.Fatalf("status %d: expected 1 check", st)
		}
		ts.Close()
	}
	deadClient := jenkins.NewClientWith("http://127.0.0.1:1", "Basic dGVzdA==", nil)
	deadRep := &doctorReport{}
	(&Env{Stdout: io.Discard, Stderr: io.Discard}).checkBlueOcean(context.Background(), deadRep, deadClient)
	(&Env{Stdout: io.Discard, Stderr: io.Discard}).checkBuild(context.Background(), deadRep, deadClient, "pipelines/a/1")
	if len(deadRep.Checks) != 2 {
		t.Fatalf("expected 2 failed checks, got %d", len(deadRep.Checks))
	}

	// copyFailure error path
	wErr := watch.New(watch.OpsSource{Ops: &jenkins.Operations{Client: deadClient}}, nil, nil, watch.Options{})
	fn := (&Env{Stdout: io.Discard, Stderr: io.Discard}).copyFailure(wErr)
	msg := fn(context.Background(), watch.Failure{
		Info:  jenkins.PipelineInfo{Path: "pipelines/a", BuildNumber: 1},
		Build: jenkins.BuildSummary{ID: "1"},
	})
	if !strings.Contains(msg, "Failed to fetch failure details") {
		t.Fatalf("unexpected copyFailure message: %s", msg)
	}
}
