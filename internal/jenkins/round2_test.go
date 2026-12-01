package jenkins

import (
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
)

func TestStalledBodyTimesOut(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte(`[{"id":"1",`))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	c.idle = 150 * time.Millisecond
	start := time.Now()
	_, err := c.GetJSON(context.Background(), "/stall")
	if kindOf(err) != apperr.KindNetwork || !strings.Contains(err.Error(), "stopped sending data") {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

func TestSlowButSteadyBodyIsNotCutOff(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 6; i++ {
			_, _ = w.Write([]byte("line\n"))
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
	})
	c.idle = 200 * time.Millisecond
	out, err := c.GetText(context.Background(), "/steady")
	if err != nil || strings.Count(out, "line") != 6 {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestOversizedAndCompressionBombResponsesAreRejected(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			_, _ = w.Write([]byte(strings.Repeat("x", 3<<20)))
		case "/bomb":
			w.Header().Set("Content-Encoding", "gzip")
			zw := gzip.NewWriter(w)
			chunk := make([]byte, 1<<20)
			for i := 0; i < 200; i++ { // 200 MiB once unpacked, a few hundred KiB on the wire
				_, _ = zw.Write(chunk)
			}
			_ = zw.Close()
		}
	})
	c.maxJSON, c.maxText = 1<<20, 2<<20
	for _, path := range []string{"/big", "/bomb"} {
		_, err := c.GetText(context.Background(), path)
		if kindOf(err) != apperr.KindNetwork || !strings.Contains(err.Error(), "larger than") {
			t.Errorf("%s: err = %v", path, err)
		}
	}
	if _, err := c.GetJSON(context.Background(), "/big"); err == nil {
		t.Error("JSON limit not applied")
	}
}

func TestAuthorizationDoesNotFollowRedirectsToAnotherPort(t *testing.T) {
	var gotAuth string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("[]"))
	}))
	defer other.Close()
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL+"/x", http.StatusFound) })
	if _, err := c.GetJSON(context.Background(), "/start"); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "" {
		t.Errorf("credentials sent to another origin: %q", gotAuth)
	}
}

func TestRedirectsOnTheSameOriginKeepAuthorization(t *testing.T) {
	var gotAuth string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("[]"))
	})
	if _, err := c.GetJSON(context.Background(), "/start"); err != nil || gotAuth != "Basic abc" {
		t.Errorf("auth=%q err=%v", gotAuth, err)
	}
}

func TestHTTPSToHTTPRedirectIsRefused(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the downgraded request must not be sent")
	}))
	defer plain.Close()
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/x", http.StatusFound)
	}))
	defer tls.Close()
	c := NewClientWith(tls.URL, "Basic abc", tls.Client().Transport)
	_, err := c.GetJSON(context.Background(), "/start")
	if err == nil || !strings.Contains(err.Error(), "https to http") {
		t.Errorf("err = %v", err)
	}
}

func TestServerProvidedNodeIDsCannotClimbPaths(t *testing.T) {
	info := PipelineInfo{Path: "pipelines/P/a", BuildNumber: 1}
	cases := map[string]string{
		"..":    "/nodes/%2E%2E/log/",
		".":     "/nodes/%2E/log/",
		"a/b":   "/nodes/a%2Fb/log/",
		"12":    "/nodes/12/log/",
		"a b?c": "/nodes/a%20b%3Fc/log/",
	}
	for id, want := range cases {
		if got := NodeConsoleAPIPath(info, id); !strings.HasSuffix(got, want) {
			t.Errorf("NodeConsoleAPIPath(%q) = %q, want suffix %q", id, got, want)
		}
	}
	if got := NodeWebURL("https://j", info, ".."); !strings.HasSuffix(got, "/pipeline/%2E%2E") {
		t.Errorf("NodeWebURL = %q", got)
	}
}

func TestFailureReportSurvivesNodeWithoutLog(t *testing.T) {
	ops := opsFor(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/nodes/"):
			_, _ = w.Write([]byte(`[{"id":"1","displayName":"No log","result":"FAILURE","state":"FINISHED","actions":[]},
			                        {"id":"2","displayName":"Has log","result":"FAILURE","state":"FINISHED","actions":[]}]`))
		case strings.HasSuffix(r.URL.Path, "/nodes/2/log/"):
			_, _ = w.Write([]byte("boom"))
		default:
			http.NotFound(w, r)
		}
	})
	got, err := ops.FailureReport(context.Background(), "pipelines/P/a/1", FailureOptions{Console: readAll})
	if err != nil || len(got) != 2 {
		t.Fatalf("reports=%v err=%v", got, err)
	}
	if got[0].ConsoleOutput != nil || got[1].ConsoleOutput == nil || *got[1].ConsoleOutput != "boom" {
		t.Errorf("console outputs = %v / %v", got[0].ConsoleOutput, got[1].ConsoleOutput)
	}
}
