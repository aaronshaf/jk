package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCov100ServeSkipsBlankLinesAndDefaultsNullID(t *testing.T) {
	srv := NewServer("1.0.0", covRunner("", "", 0))
	in := strings.NewReader("\n   \n" + `{"jsonrpc":"1.0","method":"ping"}` + "\n")
	out := &covBuf{}
	if err := srv.Serve(context.Background(), in, out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, `"id":null`) || !strings.Contains(got, "invalid JSON-RPC 2.0 request") {
		t.Fatalf("expected invalid-request response with null id, got: %s", got)
	}
	if strings.Count(got, "\n") != 1 {
		t.Fatalf("blank lines should produce no output, got: %q", got)
	}
}

func TestCov100SubscribeReadFailureOnFreshServer(t *testing.T) {
	srv := NewServer("1.0.0", covRunner("", "boom", 2))
	_, rpcErr := srv.handleResourcesSubscribe(context.Background(), json.RawMessage(`{"uri":"jenkins://views"}`))
	if rpcErr == nil || rpcErr.Code != codeResourceFailure {
		t.Fatalf("expected resource failure, got %v", rpcErr)
	}
	if len(srv.subs) != 0 {
		t.Fatalf("failed subscribe must not register the uri: %v", srv.subs)
	}
}

func TestCov100WatchStopsWhenContextCancelledMidPass(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv := NewServer("1.0.0", func(context.Context, []string, string, string) (string, string, int) {
		cancel()
		return `{"v":1}`, "", 0
	}, WithPollInterval(time.Millisecond))
	srv.subs["jenkins://server"] = "old"
	srv.subs["jenkins://jobs"] = "old"

	done := make(chan struct{})
	go func() {
		srv.watchSubscriptions(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("watchSubscriptions did not return after cancellation")
	}
}

func TestCov100WriteFailuresAreSilent(t *testing.T) {
	srv := NewServer("", nil)
	out := &covBuf{}
	srv.writer = out
	srv.writeResponse(rpcResponse{JSONRPC: jsonrpcVersion, Result: func() {}})
	srv.writeNotification(rpcNotification{JSONRPC: jsonrpcVersion, Method: "m", Params: func() {}})
	if out.String() != "" {
		t.Fatalf("unmarshalable payloads must not be written: %q", out.String())
	}
}

func TestCov100NextBackoff(t *testing.T) {
	const base = 2 * time.Second
	cases := []struct {
		name   string
		cur    time.Duration
		failed bool
		want   time.Duration
	}{
		{"clean poll resets to base", 8 * time.Second, false, base},
		{"first failure doubles", base, true, 4 * time.Second},
		{"doubling below cap", 2 * time.Minute, true, 4 * time.Minute},
		{"doubling past cap clamps", 3 * time.Minute, true, maxPollBackoff},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := nextBackoff(tc.cur, base, tc.failed); got != tc.want {
				t.Fatalf("nextBackoff(%v, %v, %v) = %v, want %v", tc.cur, base, tc.failed, got, tc.want)
			}
		})
	}
}

func TestCov100WatchLeavesUnchangedResourcesAlone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv := NewServer("1.0.0", func(context.Context, []string, string, string) (string, string, int) {
		cancel()
		return `{"v":1}`, "", 0
	}, WithPollInterval(time.Millisecond))
	srv.subs["jenkins://server"] = hashText(`{"v":1}`)
	out := &covBuf{}
	srv.writer = out

	srv.watchSubscriptions(ctx)
	if strings.Contains(out.String(), "notifications/resources/updated") {
		t.Fatalf("unchanged resource must not notify: %s", out.String())
	}
}
