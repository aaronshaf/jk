package watch

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/jenkins"
)

type stubSource struct {
	buildsFn      func(ctx context.Context, locator string, limit int) ([]jenkins.BuildSummary, error)
	nodesFn       func(ctx context.Context, info jenkins.PipelineInfo) ([]jenkins.BuildNode, error)
	nodeConsoleFn func(ctx context.Context, info jenkins.PipelineInfo, nodeID string) (string, error)
	baseURL       string
}

func (s *stubSource) Builds(ctx context.Context, locator string, limit int) ([]jenkins.BuildSummary, error) {
	if s.buildsFn != nil {
		return s.buildsFn(ctx, locator, limit)
	}
	return nil, nil
}

func (s *stubSource) Nodes(ctx context.Context, info jenkins.PipelineInfo) ([]jenkins.BuildNode, error) {
	if s.nodesFn != nil {
		return s.nodesFn(ctx, info)
	}
	return nil, nil
}

func (s *stubSource) NodeConsole(ctx context.Context, info jenkins.PipelineInfo, nodeID string) (string, error) {
	if s.nodeConsoleFn != nil {
		return s.nodeConsoleFn(ctx, info, nodeID)
	}
	return "", nil
}

func (s *stubSource) BaseURL() string {
	if s.baseURL != "" {
		return s.baseURL
	}
	return "https://jenkins.example.com"
}

func newStubWatcher(t *testing.T, src Source, clk Clock, opts Options) *Watcher {
	t.Helper()
	w := New(src, nil, clk, opts)
	if _, err := w.Init(context.Background(), []string{"pipelines/MyProject/main"}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	return w
}

func TestCov100_RenderAndBuildTime(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	out := Render(Snapshot{
		Message: "status msg",
	}, RenderOptions{
		Now:    now,
		Screen: true,
	})
	for _, want := range []string{"Initializing...", "status msg", "Connecting..."} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in render output:\n%s", want, out)
		}
	}

	yesterday := now.Add(-24 * time.Hour)
	if got := buildTime(yesterday, now); !strings.Contains(got, yesterday.Format("Jan 2")) {
		t.Fatalf("expected date in buildTime, got %q", got)
	}
}

func TestCov100_WatcherAndReportEdgeCases(t *testing.T) {
	t.Run("init_cancelled_ctx", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		src := &stubSource{
			buildsFn: func(ctx context.Context, _ string, _ int) ([]jenkins.BuildSummary, error) {
				return nil, context.Canceled
			},
		}
		w := New(src, nil, newClock(), Options{})
		if _, err := w.Init(ctx, []string{"pipelines/MyProject/main"}); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})

	t.Run("initError_non_apperr", func(t *testing.T) {
		src := &stubSource{
			buildsFn: func(context.Context, string, int) ([]jenkins.BuildSummary, error) {
				return nil, errors.New("plain error")
			},
		}
		w := New(src, nil, newClock(), Options{})
		if _, err := w.Init(context.Background(), []string{"pipelines/MyProject/main"}); err != nil {
			t.Fatalf("expected nil initError for plain error, got %v", err)
		}
	})

	t.Run("poll_trylock_busy", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		w := newStubWatcher(t, &stubSource{}, newClock(), Options{})
		w.src = &stubSource{
			buildsFn: func(context.Context, string, int) ([]jenkins.BuildSummary, error) {
				close(started)
				<-release
				return nil, nil
			},
		}
		done := make(chan struct{})
		go func() {
			_, _ = w.Poll(context.Background())
			close(done)
		}()
		<-started
		f, err := w.Poll(context.Background())
		if f != nil || err != nil {
			t.Fatalf("expected (nil, nil) while poll in progress, got (%v, %v)", f, err)
		}
		close(release)
		<-done
	})

	t.Run("fetch_ctx_cancelled_after_builds", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		w := newStubWatcher(t, &stubSource{}, newClock(), Options{})
		w.src = &stubSource{
			buildsFn: func(context.Context, string, int) ([]jenkins.BuildSummary, error) {
				cancel()
				return nil, nil
			},
		}
		if _, err := w.Poll(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled after builds, got %v", err)
		}
	})

	t.Run("scan_non_numeric_id_and_failedNodes_err_and_startTime", func(t *testing.T) {
		fail := "FAILURE"
		fin := "FINISHED"
		badTime := "not-a-time"
		src := &stubSource{
			buildsFn: func(context.Context, string, int) ([]jenkins.BuildSummary, error) {
				return []jenkins.BuildSummary{
					{ID: "abc", State: &fin, Result: &fail},
					{ID: "10", State: &fin, Result: &fail, StartTime: &badTime},
				}, nil
			},
			nodesFn: func(context.Context, jenkins.PipelineInfo) ([]jenkins.BuildNode, error) {
				return nil, errors.New("nodes failed")
			},
		}
		w := newStubWatcher(t, src, newClock(), Options{})
		if len(w.Snapshot().Failures) != 1 || len(w.Snapshot().Failures[0].FailedNodes) != 0 {
			t.Fatalf("unexpected failures: %+v", w.Snapshot().Failures)
		}
		if !startTime(jenkins.BuildSummary{}).IsZero() {
			t.Fatal("expected zero time for nil StartTime")
		}
		if !startTime(jenkins.BuildSummary{StartTime: &badTime}).IsZero() {
			t.Fatal("expected zero time for unparseable StartTime")
		}
	})

	t.Run("selected_empty", func(t *testing.T) {
		w := newStubWatcher(t, &stubSource{}, newClock(), Options{})
		if _, ok := w.Selected(); ok {
			t.Fatal("expected Selected() false when empty")
		}
	})

	t.Run("report_errors_and_branches", func(t *testing.T) {
		fail := "FAILURE"
		w := newStubWatcher(t, &stubSource{}, newClock(), Options{})
		info := jenkins.PipelineInfo{Path: "pipelines/app", BuildNumber: 1}

		// Nodes error
		w.src = &stubSource{
			nodesFn: func(context.Context, jenkins.PipelineInfo) ([]jenkins.BuildNode, error) {
				return nil, errors.New("nodes err")
			},
		}
		if _, err := w.Report(context.Background(), info); err == nil {
			t.Fatal("expected Nodes error")
		}

		// NodeConsole error
		w.src = &stubSource{
			nodesFn: func(context.Context, jenkins.PipelineInfo) ([]jenkins.BuildNode, error) {
				return []jenkins.BuildNode{{ID: "1", Result: &fail}}, nil
			},
			nodeConsoleFn: func(context.Context, jenkins.PipelineInfo, string) (string, error) {
				return "", errors.New("console err")
			},
		}
		if _, err := w.Report(context.Background(), info); err == nil {
			t.Fatal("expected NodeConsole error")
		}

		// Sub-build: nil/empty link, invalid href, already visited, KindNotFound, valid sub
		var appNode jenkins.BuildNode
		if err := json.Unmarshal([]byte(`{
			"id": "1",
			"actions": [
				{},
				{"link": {"href": ""}},
				{"link": {"href": "not-a-locator"}},
				{"link": {"href": "/blue/rest/organizations/jenkins/pipelines/app/runs/1/"}},
				{"link": {"href": "/blue/rest/organizations/jenkins/pipelines/nf/runs/3/"}},
				{"link": {"href": "/blue/rest/organizations/jenkins/pipelines/sub/runs/2/"}}
			]
		}`), &appNode); err != nil {
			t.Fatal(err)
		}
		var boomNode jenkins.BuildNode
		if err := json.Unmarshal([]byte(`{
			"id": "1",
			"actions": [
				{"link": {"href": "/blue/rest/organizations/jenkins/pipelines/boom/runs/4/"}}
			]
		}`), &boomNode); err != nil {
			t.Fatal(err)
		}

		w.src = &stubSource{
			nodesFn: func(_ context.Context, p jenkins.PipelineInfo) ([]jenkins.BuildNode, error) {
				switch p.Path {
				case "pipelines/app":
					return []jenkins.BuildNode{appNode}, nil
				case "pipelines/nf":
					return nil, apperr.New(apperr.KindNotFound, "gone")
				case "pipelines/sub":
					return []jenkins.BuildNode{{ID: "2", Result: &fail}}, nil
				}
				return nil, nil
			},
		}
		reps, err := w.Report(context.Background(), info)
		if err != nil || len(reps) != 1 {
			t.Fatalf("expected 1 report from sub, got %d, err=%v", len(reps), err)
		}

		// Non-NotFound sub-build error propagates
		w.src = &stubSource{
			nodesFn: func(_ context.Context, p jenkins.PipelineInfo) ([]jenkins.BuildNode, error) {
				if p.Path == "pipelines/app" {
					return []jenkins.BuildNode{boomNode}, nil
				}
				return nil, apperr.New(apperr.KindInternal, "boom")
			},
		}
		if _, err := w.Report(context.Background(), info); err == nil {
			t.Fatal("expected sub-build non-NotFound error")
		}
	})
}

func TestCov100_RunLoop(t *testing.T) {
	t.Run("screen_redraw_refresh_while_polling_copy_empty_up_down_interrupt", func(t *testing.T) {
		clk := newClock()
		pollStarted := make(chan struct{})
		pollRelease := make(chan struct{})
		w := newStubWatcher(t, &stubSource{}, clk, Options{
			Interval: 10 * time.Second,
		})
		w.src = &stubSource{
			buildsFn: func(context.Context, string, int) ([]jenkins.BuildSummary, error) {
				select {
				case pollStarted <- struct{}{}:
				default:
				}
				<-pollRelease
				return nil, nil
			},
		}

		keys := make(chan Key, 10)
		var out syncBuf
		done := make(chan error, 1)
		go func() {
			done <- w.Run(context.Background(), UI{
				Out:    &out,
				Screen: true,
				Keys:   keys,
			})
		}()

		// Wait for both tickers (pollTick, redrawTick) to be created.
		<-clk.created
		<-clk.created

		// Copy when empty, Up, Down, Redraw tick
		keys <- KeyCopy
		keys <- KeyUp
		keys <- KeyDown
		clk.fire(redrawEvery)

		// Refresh then fire pollTick while polling == true to hit startPoll early return
		keys <- KeyRefresh
		<-pollStarted
		clk.fire(10 * time.Second)
		close(pollRelease)

		// Interrupt returns context.Canceled
		keys <- KeyInterrupt
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if !strings.Contains(out.String(), showCursor) {
			t.Fatal("expected showCursor on screen stop")
		}
	})

	t.Run("closed_keys_channel_then_cancel", func(t *testing.T) {
		clk := newClock()
		w := newStubWatcher(t, &stubSource{}, clk, Options{
			Interval: 10 * time.Second,
		})
		keys := make(chan Key)
		close(keys)

		ctx, cancel := context.WithCancel(context.Background())
		var out syncBuf
		done := make(chan error, 1)
		go func() {
			done <- w.Run(ctx, UI{
				Out:   &out,
				Quiet: true,
				Keys:  keys,
			})
		}()
		<-clk.created
		<-clk.created
		time.Sleep(5 * time.Millisecond)
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})
}
