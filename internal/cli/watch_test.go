package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
)

// pingBuf closes ready once the written text contains marker.
type pingBuf struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	marker string
	ready  chan struct{}
	fired  bool
}

func (b *pingBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Write(p)
	if !b.fired && strings.Contains(b.buf.String(), b.marker) {
		b.fired = true
		close(b.ready)
	}
	return len(p), nil
}

func (b *pingBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func watchServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/runs/") {
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id": "12", "result": "FAILURE", "state": "FINISHED",
				"_links": map[string]any{"self": map[string]string{"href": "/x/12"}},
			}})
			return
		}
		_, _ = w.Write([]byte(`[{"id":"3","displayName":"Lint","result":"FAILURE","state":"FINISHED"}]`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func writeDirectConfig(t *testing.T, url string) {
	t.Helper()
	path := wizHome(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := `{"jenkinsUrl":"` + url + `","auth":{"type":"direct","username":"u","apiToken":"t"}}`
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWatchSmokeStopsOnCancel(t *testing.T) {
	srv := watchServer(t)
	writeDirectConfig(t, srv.URL)

	out := &pingBuf{marker: "Watching 1 pipeline", ready: make(chan struct{})}
	var errb bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		done <- Execute(ctx, []string{"watch", "--no-notify", "--interval", "5", "--limit", "500", "pipelines/MyProject/main"},
			&Env{Stdin: strings.NewReader(""), Stdout: out, Stderr: &errb})
	}()
	<-out.ready
	cancel()
	if code := <-done; code != apperr.ExitInterrupted {
		t.Fatalf("exit %d, stderr: %s", code, errb.String())
	}
	s := out.String()
	for _, want := range []string{"Initializing watch...", "MyProject/main", "(last: #12)", "● MyProject/main #12", "✗ Lint", "Stopped watching."} {
		if !strings.Contains(s, want) {
			t.Errorf("stdout missing %q:\n%s", want, s)
		}
	}
	for _, want := range []string{"Warning: Minimum interval is 10 seconds", "Warning: Limit capped at 100 to prevent excessive API calls"} {
		if !strings.Contains(errb.String(), want) {
			t.Errorf("stderr missing %q: %s", want, errb.String())
		}
	}
}

func TestWatchReadsLocatorFromStdin(t *testing.T) {
	srv := watchServer(t)
	writeDirectConfig(t, srv.URL)
	out := &pingBuf{marker: "Watching 1 pipeline", ready: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		done <- Execute(ctx, []string{"watch", "--no-notify", "--quiet=false"},
			&Env{Stdin: strings.NewReader("  pipelines/MyProject/main\n"), Stdout: out, Stderr: &bytes.Buffer{}})
	}()
	<-out.ready
	cancel()
	<-done
}

func TestWatchUsageErrors(t *testing.T) {
	writeDirectConfig(t, "http://127.0.0.1:1")
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no locator", []string{"watch"}, "Missing required argument <pipeline>"},
		{"bad limit", []string{"watch", "--limit", "0", "pipelines/A/b"}, "--limit must be a positive number"},
		{"unknown flag", []string{"watch", "--nope", "pipelines/A/b"}, "unknown flag"},
		{"bad int", []string{"watch", "--interval", "abc", "pipelines/A/b"}, "invalid argument"},
		{"no valid locator", []string{"watch", "--quiet", "nonsense"}, "No valid pipelines to watch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errb bytes.Buffer
			code := Execute(context.Background(), tt.args, &Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb})
			if code != apperr.ExitUsage || !strings.Contains(errb.String(), tt.want) {
				t.Fatalf("exit %d, stderr: %s", code, errb.String())
			}
		})
	}
}
