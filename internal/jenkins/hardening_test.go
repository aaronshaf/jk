package jenkins

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
)

func TestPostRejectsPermanentAndMethodPreservingRedirects(t *testing.T) {
	for _, status := range []int{301, 307, 308} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "https://jenkins.example.com/job/x/stop")
			w.WriteHeader(status)
		})
		err := c.Post(context.Background(), "/job/x/stop")
		if kindOf(err) != apperr.KindNetwork || !strings.Contains(err.Error(), "check jenkinsUrl") {
			t.Errorf("status %d: err = %v", status, err)
		}
	}
	for _, status := range []int{302, 303} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/job/x/")
			w.WriteHeader(status)
		})
		if err := c.Post(context.Background(), "/job/x/stop"); err != nil {
			t.Errorf("status %d should be accepted: %v", status, err)
		}
	}
}

func TestUserAgentIsSent(t *testing.T) {
	var got string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { got = r.UserAgent(); _, _ = w.Write([]byte("[]")) })
	if _, err := c.GetJSON(context.Background(), "/x"); err != nil || got != "jk" {
		t.Errorf("default UA = %q, err %v", got, err)
	}
	c.userAgent = "jk/v9.9.9"
	_, _ = c.GetJSON(context.Background(), "/x")
	if got != "jk/v9.9.9" {
		t.Errorf("UA = %q", got)
	}
}

func TestDefaultTransportBoundsHeadersNotBodies(t *testing.T) {
	tr, ok := defaultTransport().(*http.Transport)
	if !ok || tr.ResponseHeaderTimeout != headerTimeout {
		t.Fatalf("transport = %#v", defaultTransport())
	}
	c := NewClientWith("http://x", "a", nil)
	if c.http.Timeout != 0 || c.noRedirect.Timeout != 0 {
		t.Error("a whole-request timeout would cut off large console logs")
	}
}

func FuzzParseLocator(f *testing.F) {
	for _, s := range []string{
		"https://j/job/A/job/B/12/", "pipelines/A/B/3", "pipelines/A/B/runs/3", "https://j/job/Team%20Apps/job/x/43/",
		"https://j/blue/organizations/jenkins/pipelines/A/pipelines/B/runs/9", "", "pipelines/../x/1", "https://j/job/%2e%2e/1/",
		"https://j/blue/organizations/jenkins/Folder%2Fmulti/detail/feature%2Fx/12/pipeline/3", "https://j/blue/organizations/jenkins/A%2F..%2FB/detail/B/1/",
		"https://j/blue/organizations/jenkins/Folder%2Fjob/activity",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		if info, err := ParseLocator(in); err == nil {
			checkSafePath(t, info.Path)
			// Every parsed path must produce well-formed request paths.
			for _, p := range []string{NodesAPIPath(info), ReplayPath(info), ClassicStopPath(info), BuildWebURL("https://j", info)} {
				if strings.ContainsAny(p, " \t\r\n") || strings.Contains(p, "/../") {
					t.Fatalf("unsafe request path %q from %q", p, in)
				}
			}
		}
		if job, err := ParseJobLocator(in); err == nil {
			checkSafePath(t, job.Path)
		}
		if info, _, err := ParseNodeURL(in); err == nil {
			checkSafePath(t, info.Path)
		}
	})
}

func checkSafePath(t *testing.T, p string) {
	t.Helper()
	if !strings.HasPrefix(p, "pipelines/") {
		t.Fatalf("path %q lacks the pipelines/ prefix", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.TrimSpace(seg) == "" {
			t.Fatalf("path %q has empty or traversal segment", p)
		}
		for _, r := range seg {
			if r < 0x20 || r == 0x7f || strings.ContainsRune(`\?#;&|$`+"`<>\"'", r) {
				t.Fatalf("path %q has unsafe character %q", p, r)
			}
		}
	}
}

func TestDefaultTransportIsShared(t *testing.T) {
	if defaultTransport() != defaultTransport() {
		t.Fatal("defaultTransport should return one shared transport")
	}
	a := NewClientWith("http://127.0.0.1:1", "x", nil)
	b := NewClientWith("http://127.0.0.1:1", "x", nil)
	if a.http.Transport != b.http.Transport {
		t.Fatal("clients should share the pooled transport")
	}
}
