package jenkins

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
)

// treeServer serves a build tree: root links to children c1..cN, each of
// which fails and links back to the root (a cycle) and to a shared leaf.
type treeServer struct {
	*httptest.Server
	mu       sync.Mutex
	hits     map[string]int
	inflight atomic.Int32
	maxSeen  atomic.Int32
	delay    time.Duration
}

func newTree(t *testing.T, children int, delay time.Duration) (*treeServer, *Operations) {
	t.Helper()
	ts := &treeServer{hits: map[string]int{}, delay: delay}
	link := func(job string, n int) string {
		return fmt.Sprintf(`{"link":{"href":"/blue/rest/organizations/jenkins/pipelines/P/pipelines/%s/runs/%d/"}}`, job, n)
	}
	ts.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := ts.inflight.Add(1)
		defer ts.inflight.Add(-1)
		for {
			old := ts.maxSeen.Load()
			if cur <= old || ts.maxSeen.CompareAndSwap(old, cur) {
				break
			}
		}
		ts.mu.Lock()
		ts.hits[r.URL.Path]++
		ts.mu.Unlock()
		time.Sleep(ts.delay)

		p := strings.TrimPrefix(r.URL.Path, "/blue/rest/organizations/jenkins/pipelines/P/")
		switch {
		case p == "root/runs/1/nodes/":
			var acts []string
			for i := 1; i <= children; i++ {
				acts = append(acts, link(fmt.Sprintf("c%d", i), 1))
			}
			fmt.Fprintf(w, `[{"id":"1","displayName":"root fail","result":"FAILURE","state":"FINISHED","actions":[%s]}]`, strings.Join(acts, ","))
		case strings.HasSuffix(p, "/log/"):
			fmt.Fprintf(w, "log for %s\nERROR here\n", p)
		case strings.HasPrefix(p, "leaf/runs/1/nodes/"):
			_, _ = w.Write([]byte(`[{"id":"9","displayName":"leaf fail","result":"FAILURE","state":"FINISHED","actions":[]}]`))
		case strings.HasPrefix(p, "gone/"):
			http.NotFound(w, r)
		case strings.HasPrefix(p, "c") && strings.HasSuffix(p, "/runs/1/nodes/"):
			name := strings.SplitN(p, "/", 2)[0]
			fmt.Fprintf(w, `[{"id":"2","displayName":"%s fail","result":"FAILURE","state":"FINISHED","actions":[%s,%s,%s]}]`,
				name, link("root", 1), link("leaf", 1), link("gone", 1))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	c := NewClientWith(ts.URL, "Basic x", nil)
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return ts, &Operations{Client: c}
}

func names(rs []FailureReport) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.DisplayName)
	}
	return out
}

func readLog(r io.Reader) (string, error) {
	b, err := io.ReadAll(r)
	return string(b), err
}

func TestParallelTraversalMatchesSequentialOrder(t *testing.T) {
	_, ops := newTree(t, 12, 0)
	seq, err := ops.FailureReport(context.Background(), "pipelines/P/root/1", FailureOptions{Recursive: true, Concurrency: 1, Console: readLog})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		par, err := ops.FailureReport(context.Background(), "pipelines/P/root/1", FailureOptions{Recursive: true, Concurrency: 8, Console: readLog})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(names(par), "|") != strings.Join(names(seq), "|") {
			t.Fatalf("order differs:\n got %v\nwant %v", names(par), names(seq))
		}
		for j := range par {
			if par[j].ConsoleOutput == nil || *par[j].ConsoleOutput != *seq[j].ConsoleOutput {
				t.Fatalf("console %d differs", j)
			}
		}
	}
	// root, then c1 with its leaf, then c2..c12 (the shared leaf is reported once).
	want := []string{"root fail", "c1 fail", "leaf fail"}
	for i := 2; i <= 12; i++ {
		want = append(want, fmt.Sprintf("c%d fail", i))
	}
	if strings.Join(names(seq), "|") != strings.Join(want, "|") {
		t.Errorf("order = %v\nwant    %v", names(seq), want)
	}
}

func TestEveryBuildIsFetchedOnceAndCyclesTerminate(t *testing.T) {
	ts, ops := newTree(t, 10, 0)
	if _, err := ops.FailureReport(context.Background(), "pipelines/P/root/1", FailureOptions{Recursive: true}); err != nil {
		t.Fatal(err)
	}
	for path, n := range ts.hits {
		if n != 1 {
			t.Errorf("%s fetched %d times", path, n)
		}
	}
	if len(ts.hits) != 1+10+1+1 { // root, 10 children, shared leaf, missing build
		t.Errorf("distinct requests = %d: %v", len(ts.hits), ts.hits)
	}
}

func TestTraversalRunsInParallelWithinTheLimit(t *testing.T) {
	ts, ops := newTree(t, 12, 40*time.Millisecond)
	start := time.Now()
	if _, err := ops.FailureReport(context.Background(), "pipelines/P/root/1", FailureOptions{Recursive: true, Concurrency: 4}); err != nil {
		t.Fatal(err)
	}
	if got := ts.maxSeen.Load(); got < 2 || got > 4 {
		t.Errorf("max concurrent requests = %d, want between 2 and 4", got)
	}
	// 15 requests at 40ms: ~600ms sequentially, ~160ms with four workers.
	if elapsed := time.Since(start); elapsed > 450*time.Millisecond {
		t.Errorf("took %v, parallelism is not helping", elapsed)
	}

	ts2, ops2 := newTree(t, 12, 5*time.Millisecond)
	_, _ = ops2.FailureReport(context.Background(), "pipelines/P/root/1", FailureOptions{Recursive: true, Concurrency: 1})
	if ts2.maxSeen.Load() != 1 {
		t.Errorf("Concurrency 1 saw %d concurrent requests", ts2.maxSeen.Load())
	}
}

func TestMissingRootIsAnErrorButMissingSubBuildIsNot(t *testing.T) {
	_, ops := newTree(t, 1, 0)
	_, err := ops.FailureReport(context.Background(), "pipelines/P/gone/1", FailureOptions{Recursive: true})
	if kindOf(err) != apperr.KindNotFound {
		t.Errorf("missing root: %v", err)
	}
}

func TestSubBuildServerErrorFailsTheReport(t *testing.T) {
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/P/root/"):
			_, _ = w.Write([]byte(`[{"id":"1","displayName":"r","result":"FAILURE","state":"FINISHED","actions":[{"link":{"href":"/pipelines/P/pipelines/sub/runs/1/"}}]}]`))
		default:
			fail.Store(true)
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	ops := &Operations{Client: NewClientWith(srv.URL, "Basic x", nil)}
	_, err := ops.FailureReport(context.Background(), "pipelines/P/root/1", FailureOptions{Recursive: true})
	if !fail.Load() || kindOf(err) != apperr.KindNetwork {
		t.Errorf("err = %v", err)
	}
}

func TestCancellationStopsTheCrawlQuickly(t *testing.T) {
	_, ops := newTree(t, 30, 200*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := ops.FailureReport(ctx, "pipelines/P/root/1", FailureOptions{Recursive: true, Concurrency: 2})
	if err == nil {
		t.Fatal("expected an error")
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("took %v to stop", time.Since(start))
	}
}

func TestConsoleFilterErrorsAndMissingLogs(t *testing.T) {
	_, ops := newTree(t, 2, 0)
	_, err := ops.FailureReport(context.Background(), "pipelines/P/root/1", FailureOptions{Console: func(io.Reader) (string, error) { return "", fmt.Errorf("filter blew up") }})
	if err == nil || !strings.Contains(err.Error(), "filter blew up") {
		t.Errorf("err = %v", err)
	}
}
