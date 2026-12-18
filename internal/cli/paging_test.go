package cli

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/jenkins"
)

func TestPaginateWindows(t *testing.T) {
	var errb strings.Builder
	env := &Env{Stderr: &errb}
	items := []int{1, 2, 3, 4, 5}

	got := paginate(env, items, pageFlags{})
	if len(got) != 5 || errb.Len() != 0 {
		t.Fatalf("no limit: %v %q", got, errb.String())
	}
	got = paginate(env, items, pageFlags{limit: 2, offset: 1})
	if fmt.Sprint(got) != "[2 3]" || !strings.Contains(errb.String(), "--offset 3") {
		t.Fatalf("window: %v %q", got, errb.String())
	}
	errb.Reset()
	got = paginate(env, items, pageFlags{limit: 9, offset: 3})
	if fmt.Sprint(got) != "[4 5]" || errb.Len() != 0 {
		t.Fatalf("last page: %v %q", got, errb.String())
	}
	if got = paginate(env, items, pageFlags{offset: 5}); len(got) != 0 || got == nil {
		t.Fatalf("past end: %#v", got)
	}
	if err := (pageFlags{limit: -1}).validate(); err == nil {
		t.Fatal("negative limit should fail")
	}
	if err := (pageFlags{offset: -1}).validate(); err == nil {
		t.Fatal("negative offset should fail")
	}
}

func TestPaginateSuitesKeepsGrouping(t *testing.T) {
	var errb strings.Builder
	env := &Env{Stderr: &errb}
	suites := []jenkins.TestSuite{
		{Name: "a", Cases: []jenkins.TestCase{{Name: "a1"}, {Name: "a2"}}},
		{Name: "b", Cases: []jenkins.TestCase{{Name: "b1"}, {Name: "b2"}}},
	}
	got := paginateSuites(env, suites, pageFlags{limit: 2, offset: 1})
	if len(got) != 2 || got[0].Name != "a" || len(got[0].Cases) != 1 || got[0].Cases[0].Name != "a2" || got[1].Cases[0].Name != "b1" {
		t.Fatalf("suites: %#v", got)
	}
	if got = paginateSuites(env, suites, pageFlags{offset: 9}); len(got) != 0 {
		t.Fatalf("past end: %#v", got)
	}
}

func newPagingServer(t *testing.T) {
	t.Helper()
	isolateHOME(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		q := r.URL.Query()
		switch {
		case strings.HasSuffix(r.URL.Path, "/runs/"):
			limit, _ := strconv.Atoi(q.Get("limit"))
			var parts []string
			for i := 0; i < min(limit, 4); i++ {
				parts = append(parts, fmt.Sprintf(`{"id":"%d","result":"SUCCESS","state":"FINISHED","_links":{"self":{"href":"/r/%d/"}}}`, 10-i, i))
			}
			_, _ = io.WriteString(w, "["+strings.Join(parts, ",")+"]")
		case r.URL.Path == "/api/json" && strings.Contains(q.Get("tree"), "jobs"):
			_, _ = io.WriteString(w, `{"jobs":[{"name":"a"},{"name":"b"},{"name":"c"}]}`)
		case r.URL.Path == "/pluginManager/api/json":
			_, _ = io.WriteString(w, `{"plugins":[{"shortName":"p1","version":"1"},{"shortName":"p2","version":"2"},{"shortName":"p3","version":"3"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	writeAPIConfig(t, srv.URL)
}

func TestListCommandsPage(t *testing.T) {
	newPagingServer(t)

	r := jk(t, "", "plugins", "--limit", "1", "--offset", "1")
	r.wantCode(t, apperr.ExitOK)
	r.wantOut(t, "p2")
	r.wantErr(t, "--offset 2")
	if strings.Contains(r.stdout, "p1") || strings.Contains(r.stdout, "p3") {
		t.Fatalf("window leaked: %s", r.stdout)
	}

	r = jk(t, "", "plugins", "--offset", "-1")
	r.wantCode(t, apperr.ExitUsage)
	r.wantErr(t, "must not be negative")

	r = jk(t, "", "jobs", "--limit", "2", "--json")
	r.wantCode(t, apperr.ExitOK)
	r.wantErr(t, "--offset 2")

	r = jk(t, "", "jobs", "--offset", "-1")
	r.wantCode(t, apperr.ExitUsage)

	r = jk(t, "", "builds", "pipelines/Demo/main", "--limit", "2")
	r.wantCode(t, apperr.ExitOK)
	r.wantErr(t, "--offset 2", "--all")

	r = jk(t, "", "builds", "pipelines/Demo/main", "--all")
	r.wantCode(t, apperr.ExitOK)
	if strings.Contains(r.stderr, "More results") {
		t.Fatalf("--all should not hint: %s", r.stderr)
	}

	r = jk(t, "", "builds", "pipelines/Demo/main", "--offset", "-1")
	r.wantCode(t, apperr.ExitUsage)

	r = jk(t, "", "builds", "pipelines/Demo/main", "--all", "--limit", "2")
	r.wantCode(t, apperr.ExitUsage)
}
