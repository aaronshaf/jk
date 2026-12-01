package jenkins

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
)

func opsFor(t *testing.T, h http.HandlerFunc) *Operations {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewClientWith(srv.URL, "Basic x", nil)
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return &Operations{Client: c}
}

func TestRecursiveFailuresHandleCyclesAndMissingSubBuilds(t *testing.T) {
	var hits atomic.Int32
	ops := opsFor(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		const link = `"actions":[{"link":{"href":"/blue/rest/organizations/jenkins/pipelines/P/pipelines/%s/runs/1/"}}]`
		switch r.URL.Path {
		case "/blue/rest/organizations/jenkins/pipelines/P/a/runs/1/nodes/":
			_, _ = w.Write([]byte(`[{"id":"1","displayName":"A","result":"FAILURE","state":"FINISHED",` + strings.Replace(link, "%s", "b", 1) + `},
			                        {"id":"2","displayName":"dup","result":"SUCCESS","state":"FINISHED",` + strings.Replace(link, "%s", "b", 1) + `},
			                        {"id":"3","displayName":"gone","result":"SUCCESS","state":"FINISHED",` + strings.Replace(link, "%s", "gone", 1) + `}]`))
		case "/blue/rest/organizations/jenkins/pipelines/P/b/runs/1/nodes/":
			_, _ = w.Write([]byte(`[{"id":"1","displayName":"B","result":"FAILURE","state":"FINISHED",` + strings.Replace(link, "%s", "a", 1) + `}]`))
		default:
			http.NotFound(w, r)
		}
	})
	got, err := ops.FailureReport(context.Background(), "pipelines/P/a/1", FailureOptions{Recursive: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].DisplayName != "A" || got[1].DisplayName != "B" {
		t.Errorf("reports = %+v", got)
	}
	// a, b, gone: each fetched once despite the cycle and the duplicate link.
	if hits.Load() != 3 {
		t.Errorf("requests = %d, want 3", hits.Load())
	}
}

func TestRecursiveStopsOnRealErrors(t *testing.T) {
	ops := opsFor(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/P/a/") {
			_, _ = w.Write([]byte(`[{"id":"1","displayName":"A","result":"SUCCESS","state":"FINISHED","actions":[{"link":{"href":"/pipelines/P/pipelines/b/runs/1/"}}]}]`))
			return
		}
		w.WriteHeader(500)
	})
	_, err := ops.FailureReport(context.Background(), "pipelines/P/a/1", FailureOptions{Recursive: true})
	if kindOf(err) != apperr.KindNetwork {
		t.Errorf("err = %v, want network error", err)
	}
}

func TestShallowFailureReportAndConsoleFetchError(t *testing.T) {
	ops := opsFor(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/log/") {
			w.WriteHeader(500)
			return
		}
		_, _ = w.Write([]byte(`[{"id":"1","displayName":"A","result":"FAILURE","state":"FINISHED","actions":[]}]`))
	})
	r, err := ops.FailureReport(context.Background(), "pipelines/P/a/1", FailureOptions{})
	if err != nil || len(r) != 1 || r[0].ConsoleOutput != nil {
		t.Fatalf("report = %+v err=%v", r, err)
	}
	if _, err := ops.FailureReport(context.Background(), "pipelines/P/a/1", FailureOptions{Console: readAll}); kindOf(err) != apperr.KindNetwork {
		t.Errorf("console error = %v", err)
	}
	if _, err := ops.FailureReport(context.Background(), "bad", FailureOptions{}); kindOf(err) != apperr.KindUsage {
		t.Errorf("locator error = %v", err)
	}
}

func TestOperationErrorMapping(t *testing.T) {
	ops := opsFor(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	ctx := context.Background()

	if _, err := ops.BuildNodes(ctx, "pipelines/P/a/1"); kindOf(err) != apperr.KindNotFound {
		t.Errorf("BuildNodes: %v", err)
	}
	if _, err := ops.NodeConsole(ctx, PipelineInfo{Path: "pipelines/P/a", BuildNumber: 1}, "9"); kindOf(err) != apperr.KindNotFound {
		t.Errorf("NodeConsole: %v", err)
	}
	if err := ops.Stop(ctx, "pipelines/P/a/1"); kindOf(err) != apperr.KindNotFound {
		t.Errorf("Stop: %v", err)
	}
	if err := ops.Retrigger(ctx, "pipelines/P/a/1", "Stage"); kindOf(err) != apperr.KindNotFound {
		t.Errorf("Retrigger: %v", err)
	}
	if _, err := ops.Builds(ctx, "pipelines/P/a", 5); kindOf(err) != apperr.KindNotFound {
		t.Errorf("Builds: %v", err)
	}
	for name, err := range map[string]error{
		"BuildNodes": func() error { _, e := ops.BuildNodes(ctx, "x"); return e }(),
		"Builds":     func() error { _, e := ops.Builds(ctx, "x", 1); return e }(),
		"Stop":       ops.Stop(ctx, "x"),
		"Retrigger":  ops.Retrigger(ctx, "x", ""),
	} {
		if kindOf(err) != apperr.KindUsage {
			t.Errorf("%s with bad locator: %v", name, err)
		}
	}
}

func readAll(r io.Reader) (string, error) {
	b, err := io.ReadAll(r)
	return string(b), err
}
