package jenkins

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
)

func jobsJSON(n int) string {
	var parts []string
	for i := 0; i < n; i++ {
		parts = append(parts, fmt.Sprintf(`{"name":"j%d","fullName":"j%d","url":"u"}`, i, i))
	}
	return `{"jobs":[` + strings.Join(parts, ",") + `]}`
}

func TestJobsPageRanges(t *testing.T) {
	var gotTree string
	o := extOps(t, func(w http.ResponseWriter, r *http.Request) {
		gotTree = r.URL.Query().Get("tree")
		switch r.URL.Path {
		case "/api/json":
			_, _ = io.WriteString(w, jobsJSON(3))
		case "/job/few/api/json":
			_, _ = io.WriteString(w, jobsJSON(2))
		case "/job/none/api/json":
			_, _ = io.WriteString(w, `{"jobs":null}`)
		case "/job/bad/api/json":
			_, _ = io.WriteString(w, `{"jobs":`)
		default:
			http.NotFound(w, r)
		}
	})
	ctx := context.Background()

	jobs, more, err := o.JobsPage(ctx, "", 1, 2)
	if err != nil || !more || len(jobs) != 2 || !strings.HasSuffix(gotTree, "{1,4}") {
		t.Fatalf("limit page: jobs=%d more=%v tree=%q err=%v", len(jobs), more, gotTree, err)
	}
	jobs, more, err = o.JobsPage(ctx, "pipelines/few", 0, 5)
	if err != nil || more || len(jobs) != 2 {
		t.Fatalf("short page: jobs=%d more=%v err=%v", len(jobs), more, err)
	}
	jobs, more, err = o.JobsPage(ctx, "pipelines/none", 0, 5)
	if err != nil || more || jobs == nil || len(jobs) != 0 {
		t.Fatalf("null jobs: %#v more=%v err=%v", jobs, more, err)
	}
	jobs, _, err = o.JobsPage(ctx, "", 1, 0)
	if err != nil || len(jobs) != 2 || strings.Contains(gotTree, "{") && strings.HasSuffix(gotTree, "}") {
		t.Fatalf("offset only: jobs=%d tree=%q err=%v", len(jobs), gotTree, err)
	}
	jobs, _, err = o.JobsPage(ctx, "", 9, 0)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("offset past end: %v %v", jobs, err)
	}
	if _, _, err = o.JobsPage(ctx, "", -1, 0); err == nil {
		t.Fatal("negative offset should fail")
	}
	if _, _, err = o.JobsPage(ctx, "", 0, -1); err == nil {
		t.Fatal("negative limit should fail")
	}
	if _, _, err = o.JobsPage(ctx, "pipelines/missing", 0, 0); !isKind(err, apperr.KindNotFound) {
		t.Fatalf("missing folder: %v", err)
	}
	if _, _, err = o.JobsPage(ctx, "pipelines/bad", 0, 0); err == nil {
		t.Fatal("invalid JSON should fail")
	}
	if _, _, err = o.JobsPage(ctx, "http://[::1", 0, 0); err == nil {
		t.Fatal("invalid folder locator should fail")
	}
}

func runsJSON(from, n int) string {
	var parts []string
	for i := from; i < from+n; i++ {
		parts = append(parts, fmt.Sprintf(`{"id":"%d","result":"SUCCESS","state":"FINISHED","_links":{"self":{"href":"/x/%d/"}}}`, 1000-i, i))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func TestBuildsPageWindows(t *testing.T) {
	const total = 150
	var calls []string
	o := extOps(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if strings.Contains(r.URL.Path, "/gone/") {
			http.NotFound(w, r)
			return
		}
		if strings.Contains(r.URL.Path, "/broken/") {
			_, _ = io.WriteString(w, `{`)
			return
		}
		start, _ := strconv.Atoi(q.Get("start"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		calls = append(calls, url.Values{"start": {q.Get("start")}, "limit": {q.Get("limit")}}.Encode())
		n := min(limit, max(total-start, 0))
		_, _ = io.WriteString(w, runsJSON(start, n))
	})
	ctx := context.Background()
	const job = "pipelines/Team/app"

	builds, more, err := o.BuildsPage(ctx, job, 0, 2)
	if err != nil || !more || len(builds) != 2 {
		t.Fatalf("limit 2: %d more=%v err=%v", len(builds), more, err)
	}
	if calls[0] != "limit=3&start=" {
		t.Fatalf("first call = %q, want limit=3 without start", calls[0])
	}

	calls = nil
	builds, more, err = o.BuildsPage(ctx, job, 148, 5)
	if err != nil || more || len(builds) != 2 || !strings.HasPrefix(calls[0], "limit=6&start=148") {
		t.Fatalf("tail page: %d more=%v calls=%v err=%v", len(builds), more, calls, err)
	}

	calls = nil
	builds, more, err = o.BuildsPage(ctx, job, 0, 0)
	if err != nil || more || len(builds) != total || len(calls) != 2 {
		t.Fatalf("all: %d more=%v calls=%v err=%v", len(builds), more, calls, err)
	}

	calls = nil
	builds, more, err = o.BuildsPage(ctx, job, 0, 120)
	if err != nil || !more || len(builds) != 120 || len(calls) != 2 {
		t.Fatalf("limit 120: %d more=%v calls=%v err=%v", len(builds), more, calls, err)
	}

	builds, more, err = o.BuildsPage(ctx, job, total, 0)
	if err != nil || more || len(builds) != 0 {
		t.Fatalf("past end: %d more=%v err=%v", len(builds), more, err)
	}

	if _, _, err = o.BuildsPage(ctx, job, -1, 1); err == nil {
		t.Fatal("negative offset should fail")
	}
	if _, _, err = o.BuildsPage(ctx, job, 0, -1); err == nil {
		t.Fatal("negative limit should fail")
	}
	if _, _, err = o.BuildsPage(ctx, "http://[::1", 0, 1); err == nil {
		t.Fatal("invalid locator should fail")
	}
	if _, _, err = o.BuildsPage(ctx, "pipelines/gone", 0, 1); !isKind(err, apperr.KindNotFound) {
		t.Fatalf("missing job: %v", err)
	}
	if _, _, err = o.BuildsPage(ctx, "pipelines/broken", 0, 1); err == nil {
		t.Fatal("invalid JSON should fail")
	}
}

func isKind(err error, k apperr.Kind) bool {
	ae, ok := apperr.As(err)
	return ok && ae.Kind == k
}
