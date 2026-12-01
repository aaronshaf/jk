package jenkins

import (
	"context"
	"crypto/tls"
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

type sleepLog struct {
	mu sync.Mutex
	d  []time.Duration
}

func (l *sleepLog) sleep(_ context.Context, d time.Duration) error {
	l.mu.Lock()
	l.d = append(l.d, d)
	l.mu.Unlock()
	return nil
}

func retryClient(t *testing.T, h http.HandlerFunc) (*Client, *sleepLog) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	log := &sleepLog{}
	c := NewClientWith(srv.URL, "Basic abc", nil)
	c.sleep = log.sleep
	return c, log
}

func TestGETRetriesTransientStatuses(t *testing.T) {
	for _, status := range []int{429, 502, 503, 504} {
		var calls atomic.Int32
		c, log := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) < 3 {
				w.WriteHeader(status)
				return
			}
			_, _ = w.Write([]byte("[]"))
		})
		if _, err := c.GetJSON(context.Background(), "/x"); err != nil {
			t.Errorf("status %d: %v", status, err)
		}
		if calls.Load() != 3 || len(log.d) != 2 {
			t.Errorf("status %d: calls=%d sleeps=%v, want 3 calls and 2 sleeps", status, calls.Load(), log.d)
		}
		if len(log.d) == 2 && log.d[1] <= log.d[0] {
			t.Errorf("status %d: backoff should grow, got %v", status, log.d)
		}
	}
}

func TestRetriesGiveUpAndReportTheLastStatus(t *testing.T) {
	var calls atomic.Int32
	c, _ := retryClient(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(503) })
	_, err := c.GetJSON(context.Background(), "/x")
	if kindOf(err) != apperr.KindNetwork || !strings.Contains(err.Error(), "HTTP 503") || calls.Load() != 3 {
		t.Errorf("err=%v calls=%d", err, calls.Load())
	}
}

func TestPermanentErrorsAreNotRetried(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 500} {
		var calls atomic.Int32
		c, log := retryClient(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(status) })
		_, _ = c.GetJSON(context.Background(), "/x")
		if calls.Load() != 1 || len(log.d) != 0 {
			t.Errorf("status %d: calls=%d sleeps=%v", status, calls.Load(), log.d)
		}
	}
}

func TestPOSTIsNeverRetried(t *testing.T) {
	var calls atomic.Int32
	c, _ := retryClient(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(503) })
	if err := c.Post(context.Background(), "/job/x/stop"); err == nil || calls.Load() != 1 {
		t.Errorf("err=%v calls=%d", err, calls.Load())
	}
}

func TestRetryAfterIsHonoredAndCapped(t *testing.T) {
	cases := []struct {
		header string
		want   time.Duration
	}{
		{"2", 2 * time.Second},
		{"0", 0},
		{"600", maxRetryDelay},
		{time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat), 0},
	}
	for _, tc := range cases {
		var calls atomic.Int32
		c, log := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				w.Header().Set("Retry-After", tc.header)
				w.WriteHeader(429)
				return
			}
			_, _ = w.Write([]byte("[]"))
		})
		if _, err := c.GetJSON(context.Background(), "/x"); err != nil {
			t.Fatal(err)
		}
		if len(log.d) != 1 || log.d[0] != tc.want {
			t.Errorf("Retry-After %q: sleeps = %v, want [%v]", tc.header, log.d, tc.want)
		}
	}
}

func TestConnectionResetIsRetried(t *testing.T) {
	var calls atomic.Int32
	c, _ := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close() // closes with no response
			return
		}
		_, _ = w.Write([]byte("[]"))
	})
	if _, err := c.GetJSON(context.Background(), "/x"); err != nil || calls.Load() != 3 {
		t.Errorf("err=%v calls=%d", err, calls.Load())
	}
}

func TestCertificateErrorsAreNotRetried(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	srv.TLS = &tls.Config{}
	srv.StartTLS()
	defer srv.Close()
	log := &sleepLog{}
	c := NewClientWith(srv.URL, "Basic abc", nil) // default transport does not trust the test CA
	c.sleep = log.sleep
	_, err := c.GetJSON(context.Background(), "/x")
	if kindOf(err) != apperr.KindNetwork || len(log.d) != 0 || calls.Load() != 0 {
		t.Errorf("err=%v sleeps=%v calls=%d", err, log.d, calls.Load())
	}
}

func TestCancellingDuringBackoffStopsRetrying(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(503) }))
	defer srv.Close()
	c := NewClientWith(srv.URL, "Basic abc", nil)
	ctx, cancel := context.WithCancel(context.Background())
	c.sleep = func(ctx context.Context, d time.Duration) error { cancel(); return sleepContext(ctx, time.Hour) }
	_, err := c.GetJSON(ctx, "/x")
	if err == nil || calls.Load() != 1 {
		t.Errorf("err=%v calls=%d", err, calls.Load())
	}
	if ctx.Err() == nil {
		t.Error("context should be cancelled")
	}
}

func TestBackoffIsBoundedAndJittered(t *testing.T) {
	c := NewClientWith("http://x", "a", nil)
	for attempt := 0; attempt < 3; attempt++ {
		base := retryBaseDelay << attempt
		for i := 0; i < 50; i++ {
			if d := c.retryDelay(attempt, nil); d < base || d > base+base/4 {
				t.Fatalf("attempt %d: delay %v outside [%v, %v]", attempt, d, base, base+base/4)
			}
		}
	}
}

func TestStreamDeliversBodyProgressivelyAndMapsErrors(t *testing.T) {
	const chunks, size = 64, 1 << 20 // 64 MiB, above the buffered cap set below
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		chunk := make([]byte, size)
		for i := 0; i < chunks; i++ {
			_, _ = w.Write(chunk)
		}
	})
	c.maxText = 16 << 20
	var total int64
	err := c.Stream(context.Background(), "/log", "text/plain", func(r io.Reader) error {
		n, err := io.Copy(io.Discard, r)
		total = n
		return err
	})
	if err != nil || total != chunks*size {
		t.Errorf("total=%d err=%v", total, err)
	}
	if _, err := c.GetText(context.Background(), "/log"); err == nil {
		t.Error("the buffered reader should still enforce its size cap")
	}
	if err := c.Stream(context.Background(), "/missing", "", func(io.Reader) error { return nil }); !isStatus(err, 404) {
		t.Errorf("404 err = %v", err)
	}
}

func TestStreamStalledBodyTimesOut(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	c.idle = 100 * time.Millisecond
	err := c.Stream(context.Background(), "/s", "", func(r io.Reader) error { _, err := io.Copy(io.Discard, r); return err })
	if kindOf(err) != apperr.KindNetwork || !strings.Contains(err.Error(), "stopped sending data") {
		t.Errorf("err = %v", err)
	}
}

func TestRedirectPolicyRefusalsAreNotRetried(t *testing.T) {
	var plainCalls atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { plainCalls.Add(1) }))
	defer plain.Close()
	var tlsCalls atomic.Int32
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tlsCalls.Add(1)
		http.Redirect(w, r, plain.URL, http.StatusFound)
	}))
	defer secure.Close()
	log := &sleepLog{}
	c := NewClientWith(secure.URL, "Basic abc", secure.Client().Transport)
	c.sleep = log.sleep
	if _, err := c.GetJSON(context.Background(), "/x"); err == nil || len(log.d) != 0 || tlsCalls.Load() != 1 || plainCalls.Load() != 0 {
		t.Errorf("err=%v sleeps=%v tlsCalls=%d plainCalls=%d", err, log.d, tlsCalls.Load(), plainCalls.Load())
	}
}
