package jenkins

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aaronshaf/jk/internal/config"
)

// cov100Status answers every request with code.
func cov100Status(t *testing.T, code int) *Operations {
	t.Helper()
	return extOps(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = io.WriteString(w, "boom")
	})
}

// cov100Body answers every request with a 200 and body.
func cov100Body(t *testing.T, body string) *Operations {
	t.Helper()
	return extOps(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	})
}

// cov100Closed returns a client whose server is already gone, so every
// request fails at the transport layer.
func cov100Closed(t *testing.T) *Operations {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	base := srv.URL
	srv.Close()
	c := NewClientWith(base, "Basic x", nil)
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return &Operations{Client: c}
}

// cov100Truncated promises 100 bytes, sends 5, then drops the connection.
func cov100Truncated(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Length", "100")
	_, _ = io.WriteString(w, "short")
}

// cov100CancelOnRead returns a client whose responses cancel cancel() on the
// first body read, so the body fails while the caller's context is done.
func cov100CancelOnRead(t *testing.T, cancel context.CancelFunc) *Operations {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "body")
	}))
	t.Cleanup(srv.Close)
	c := NewClientWith(srv.URL, "Basic x", cov100CancelRT{rt: http.DefaultTransport, cancel: cancel})
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return &Operations{Client: c}
}

type cov100CancelRT struct {
	rt     http.RoundTripper
	cancel context.CancelFunc
}

func (c cov100CancelRT) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := c.rt.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	resp.Body = cov100CancelBody{ReadCloser: resp.Body, cancel: c.cancel}
	return resp, nil
}

type cov100CancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b cov100CancelBody) Read([]byte) (int, error) {
	b.cancel()
	return 0, io.ErrUnexpectedEOF
}

func TestCov100ServerErrorsSurface(t *testing.T) {
	ctx := context.Background()
	o := cov100Status(t, http.StatusInternalServerError)
	cases := map[string]func() error{
		"WFAPIRuns":         func() error { return discard(o.WFAPIRuns(ctx, "pipelines/Team/app")) },
		"WFAPINodeDescribe": func() error { return discard(o.WFAPINodeDescribe(ctx, "pipelines/Team/app/5", "6")) },
		"BuildChanges":      func() error { return discard(o.BuildChanges(ctx, "pipelines/Team/app/5")) },
		"BuildNumberAlias":  func() error { return discard(o.BuildNumberAlias(ctx, "pipelines/Team/app", "lastBuild")) },
		"SetJobDescription": func() error { return o.SetJobDescription(ctx, "pipelines/Team/app", "d") },
		"WipeOutWorkspace":  func() error { return o.WipeOutWorkspace(ctx, "pipelines/Team/app") },
		"ScanJob":           func() error { return o.ScanJob(ctx, "pipelines/Team/app") },
		"Fingerprint":       func() error { return discard(o.Fingerprint(ctx, "abc")) },
		"CredentialDomains": func() error { return discard(o.CredentialDomains(ctx)) },
		"NodeConsole": func() error {
			return discard(o.NodeConsole(ctx, PipelineInfo{Path: "pipelines/Team/app", BuildNumber: 5}, "6"))
		},
		"Builds":             func() error { return discard(o.Builds(ctx, "pipelines/Team/app", 5)) },
		"Stop":               func() error { return o.Stop(ctx, "pipelines/Team/app/5") },
		"Retrigger":          func() error { return o.Retrigger(ctx, "pipelines/Team/app/5", "") },
		"RetriggerFromStage": func() error { return o.Retrigger(ctx, "pipelines/Team/app/5", "Build") },
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			if err := call(); err == nil {
				t.Fatal("expected an error for HTTP 500")
			}
		})
	}
}

func TestCov100TransportErrorsSurface(t *testing.T) {
	ctx := context.Background()
	o := cov100Closed(t)
	cases := map[string]func() error{
		"SetJobDescription (PostForm)": func() error { return o.SetJobDescription(ctx, "pipelines/Team/app", "d") },
		"Retrigger (PostJSON)":         func() error { return o.Retrigger(ctx, "pipelines/Team/app/5", "") },
		"ScriptConsole (postWithBody)": func() error { return discard(o.ScriptConsole(ctx, "println 1")) },
		"ServerInfo":                   func() error { return discard(o.ServerInfo(ctx)) },
		"ProgressiveConsole":           func() error { return discard(o.ProgressiveConsole(ctx, "pipelines/Team/app/5", 0)) },
		"Probe":                        func() error { return discard(o.Client.Probe(ctx, "/x")) },
		"Stream":                       func() error { return o.Client.Stream(ctx, "/x", "text/plain", func(io.Reader) error { return nil }) },
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			if err := call(); err == nil {
				t.Fatal("expected a transport error")
			}
		})
	}
}

func TestCov100SuccessPaths(t *testing.T) {
	ctx := context.Background()

	if err := cov100Status(t, http.StatusOK).Stop(ctx, "pipelines/Team/app/5"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	ok := cov100Status(t, http.StatusOK)
	if err := ok.Retrigger(ctx, "pipelines/Team/app/5", ""); err != nil {
		t.Fatalf("Retrigger replay: %v", err)
	}
	if err := ok.Retrigger(ctx, "pipelines/Team/app/5", "Build"); err != nil {
		t.Fatalf("Retrigger from stage: %v", err)
	}

	runs := cov100Body(t, `[{"id":"3","state":"FINISHED","_links":{"self":{"href":"/h"}}}]`)
	got, err := runs.Builds(ctx, "pipelines/Team/app", 5)
	if err != nil || len(got) != 1 || got[0].ID != "3" {
		t.Fatalf("Builds = %+v, %v", got, err)
	}
	if _, err := DecodeRuns([]byte("null")); err == nil {
		t.Fatal("DecodeRuns(null) should fail")
	}

	domains := cov100Body(t, `{"domains":{"k1":{"displayName":"Team"}}}`)
	list, err := domains.CredentialDomains(ctx)
	if err != nil || len(list) != 1 || list[0].URLName != "k1" {
		t.Fatalf("CredentialDomains = %+v, %v", list, err)
	}
	if _, err := cov100Body(t, "not json").CredentialDomains(ctx); err == nil {
		t.Fatal("CredentialDomains should reject invalid JSON")
	}
}

func TestCov100RelativePaths(t *testing.T) {
	ctx := context.Background()
	c := cov100Body(t, "ok").Client
	if _, err := c.PostForm(ctx, "relative", nil); err != nil {
		t.Fatalf("PostForm relative: %v", err)
	}
	if _, err := c.postWithBody(ctx, "relative", "text/plain", nil); err != nil {
		t.Fatalf("postWithBody relative: %v", err)
	}
}

func TestCov100BodyReadFailures(t *testing.T) {
	ctx := context.Background()

	truncated := extOps(t, cov100Truncated)
	if _, err := truncated.Client.DoRaw(ctx, http.MethodGet, "/x", "", nil, "text/plain"); err == nil {
		t.Fatal("DoRaw should fail on a truncated body")
	}

	t.Run("DoRaw cancelled mid-body", func(t *testing.T) {
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		o := cov100CancelOnRead(t, cancel)
		if _, err := o.Client.DoRaw(cctx, http.MethodGet, "/x", "", nil, "text/plain"); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	})

	t.Run("read cancelled mid-body", func(t *testing.T) {
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		o := cov100CancelOnRead(t, cancel)
		if _, err := o.Client.GetJSON(cctx, "/x"); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	})
}

func TestCov100RedirectLoopStops(t *testing.T) {
	o := extOps(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	if _, err := o.Client.GetJSON(context.Background(), "/loop"); err == nil || !strings.Contains(err.Error(), "10 redirects") {
		t.Fatalf("err = %v, want redirect limit", err)
	}
}

func TestCov100StreamCancelledByReader(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o := cov100Body(t, "log")
	err := o.Client.Stream(ctx, "/x", "text/plain", func(io.Reader) error {
		cancel()
		return errors.New("reader gave up")
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestCov100NewClientRejectsBadAuth(t *testing.T) {
	t.Setenv("JENKINS_URL", "")
	t.Setenv("JENKINS_USERNAME", "")
	t.Setenv("JENKINS_API_TOKEN", "")
	cfg := &config.Config{Auth: config.Auth{Type: "env"}, JenkinsURLValue: "http://127.0.0.1:1"}
	if _, err := NewClient(cfg, "jk/test"); err == nil {
		t.Fatal("expected auth configuration error")
	}
}

func TestCov100RetryableTransportErrors(t *testing.T) {
	if !retryableError(&net.DNSError{Name: "jenkins.test", IsTemporary: true}) {
		t.Error("temporary DNS failure should be retryable")
	}
	if !retryableError(&net.OpError{Op: "read", Err: errors.New("reset")}) {
		t.Error("network operation error should be retryable")
	}
}

func TestCov100WaitForQueueBuildStopsOnContext(t *testing.T) {
	t.Run("item still queued", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /queue/item/1/api/json": extJSON(`{"id":1}`),
		}))
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		if _, err := o.WaitForQueueBuild(ctx, 1, false, time.Hour); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want deadline", err)
		}
	})
	t.Run("build still running", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /queue/item/1/api/json":     extJSON(`{"id":1,"executable":{"number":5,"url":"/job/sample_job/5/"}}`),
			"GET /job/sample_job/5/api/json": extJSON(`{"number":5,"building":true}`),
		}))
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		if _, err := o.WaitForQueueBuild(ctx, 1, true, time.Hour); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want deadline", err)
		}
	})
}

func TestCov100FailureReportStopsWhenCancelledMidConsole(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ops := opsFor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"id":"1","displayName":"A","result":"FAILURE","state":"FINISHED","actions":[]}]`)
	})
	_, err := ops.FailureReport(ctx, "pipelines/P/a/1", FailureOptions{Console: func(io.Reader) (string, error) {
		cancel()
		return "", nil
	}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestCov100CrawlAndParallelExitWithoutSlots(t *testing.T) {
	// A zero-size semaphore never accepts a slot, so with a cancelled context
	// each loop must leave through the Done branch.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	o := cov100Closed(t)
	if res := o.crawl(ctx, PipelineInfo{Path: "pipelines/Team/app", BuildNumber: 1}, true, 0); len(res) != 0 {
		t.Fatalf("crawl results = %v, want none", res)
	}

	called := false
	parallel(ctx, 0, 1, func(int) { called = true })
	if called {
		t.Fatal("parallel must not run work after cancellation")
	}
}

func TestCov100SubBuildLinksSkipsUnusableLinks(t *testing.T) {
	var nodes []BuildNode
	raw := `[{"actions":[{},{"link":{"href":""}},{"link":{"href":"nope"}},{"link":{"href":"/job/Team/job/app/5/"}}]}]`
	if err := json.Unmarshal([]byte(raw), &nodes); err != nil {
		t.Fatal(err)
	}
	links := subBuildLinks(nodes)
	if len(links) != 1 || links[0].Path != "pipelines/Team/app" || links[0].BuildNumber != 5 {
		t.Fatalf("subBuildLinks = %+v", links)
	}
}

func TestCov100LocatorRejections(t *testing.T) {
	if _, err := ParseLocator("/job/MyProject/99999999999999999999999/"); err == nil {
		t.Error("ParseLocator: overflowing build number should fail")
	}
	if _, err := ParseJobLocator("/blue/organizations/jenkins/a%3Bb"); err == nil {
		t.Error("ParseJobLocator: unsafe Blue Ocean segment should fail")
	}
	if _, _, err := ParseNodeURL("/blue/organizations/jenkins/a%3Bb/detail/x/5/pipeline/7"); err == nil {
		t.Error("ParseNodeURL: unsafe Blue Ocean segment should fail")
	}
	if _, _, err := ParseNodeURL("/blue/organizations/jenkins/a%zz/detail/x/5/pipeline/7"); err == nil {
		t.Error("ParseNodeURL: undecodable Blue Ocean segment should fail")
	}
	if _, _, err := ParseNodeURL("/pipelines/Job/detail/x/99999999999999999999999/pipeline/7"); err == nil {
		t.Error("ParseNodeURL: overflowing build number should fail")
	}
}

func TestCov100NormalizePipelinePath(t *testing.T) {
	if got, ok := normalizePipelinePath("a//b"); !ok || got != "a/b" {
		t.Errorf("normalizePipelinePath(a//b) = %q, %v", got, ok)
	}
	if _, ok := normalizePipelinePath("//"); ok {
		t.Error("normalizePipelinePath(//) should reject an empty path")
	}
}

type cancelOnReadBody struct {
	cancel context.CancelFunc
}

func (b *cancelOnReadBody) Read([]byte) (int, error) {
	b.cancel()
	return 0, context.Canceled
}

func (b *cancelOnReadBody) Close() error { return nil }

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCov100ReadAndDoRawContextCanceled(t *testing.T) {
	ctx1, cancel1 := context.WithCancel(context.Background())
	c1 := NewClientWith("http://127.0.0.1", "Basic dGVzdA==", rtFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{},
			Body:       &cancelOnReadBody{cancel: cancel1},
		}, nil
	}))
	if _, err := c1.GetJSON(ctx1, "/api/json"); err != context.Canceled {
		t.Fatalf("GetJSON err = %v, want context.Canceled", err)
	}

	ctx2, cancel2 := context.WithCancel(context.Background())
	c2 := NewClientWith("http://127.0.0.1", "Basic dGVzdA==", rtFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{},
			Body:       &cancelOnReadBody{cancel: cancel2},
		}, nil
	}))
	if _, err := c2.DoRaw(ctx2, http.MethodGet, "/api/json", "", nil, "application/json"); err != context.Canceled {
		t.Fatalf("DoRaw err = %v, want context.Canceled", err)
	}
}
