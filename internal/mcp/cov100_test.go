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

func TestCov100MCPParityAdditions(t *testing.T) {
	ctx := context.Background()

	// 1. jenkins://schema/cli.json resource
	var gotArgs []string
	srv := NewServer("1.0.0", func(_ context.Context, args []string, _, _ string) (string, string, int) {
		gotArgs = append([]string(nil), args...)
		return `{"schema":"ok"}`, "", 0
	})
	mime, text, err := srv.readResource(ctx, "jenkins://schema/cli.json")
	if err != nil || mime != "application/json" || !strings.Contains(text, `"schema":"ok"`) {
		t.Fatalf("readResource schema/cli.json = (%q, %q, %v)", mime, text, err)
	}
	if len(gotArgs) != 1 || gotArgs[0] != "schema" {
		t.Fatalf("expected [schema], got %v", gotArgs)
	}

	// 2. completion/complete for view and agent
	compSrv := NewServer("1.0.0", func(_ context.Context, args []string, _, _ string) (string, string, int) {
		switch args[0] {
		case "views":
			return `[{"name":"All"},{"name":"Release"}]`, "", 0
		case "agents":
			return `[{"displayName":"Built-In Node"},{"displayName":"linux-arm64"}]`, "", 0
		default:
			return `[]`, "", 0
		}
	})
	resView, rpcErr := compSrv.handleCompletionComplete(ctx, json.RawMessage(`{"ref":{"type":"ref/prompt","name":"triage-job"},"argument":{"name":"view","value":"rel"}}`))
	if rpcErr != nil {
		t.Fatalf("view completion error: %v", rpcErr)
	}
	viewComp := resView.(map[string]any)["completion"].(map[string]any)["values"].([]string)
	if len(viewComp) != 1 || viewComp[0] != "Release" {
		t.Fatalf("unexpected view completion: %v", viewComp)
	}

	resAgent, rpcErr := compSrv.handleCompletionComplete(ctx, json.RawMessage(`{"ref":{"type":"ref/prompt","name":"triage-job"},"argument":{"name":"agent","value":"lin"}}`))
	if rpcErr != nil {
		t.Fatalf("agent completion error: %v", rpcErr)
	}
	agentComp := resAgent.(map[string]any)["completion"].(map[string]any)["values"].([]string)
	if len(agentComp) != 1 || agentComp[0] != "linux-arm64" {
		t.Fatalf("unexpected agent completion: %v", agentComp)
	}

	// 3. Tool builders for all newly added MCP parity branches
	toolsByName := map[string]toolDef{}
	for _, td := range registeredTools() {
		toolsByName[td.Name] = td
	}

	cases := []struct {
		tool    string
		args    map[string]any
		wantErr bool
		wantHas []string
	}{
		{
			tool:    "jenkins_artifacts",
			args:    map[string]any{"build": "job/a/1", "relative_path": "out/app.txt"},
			wantHas: []string{"artifacts", "--download", "out/app.txt", "job/a/1"},
		},
		{
			tool:    "jenkins_input_action",
			args:    map[string]any{"build": "job/a/1", "input_id": "Gate", "action": "proceed", "params": map[string]any{"ENV": "prod"}},
			wantHas: []string{"input", "--json", "--proceed", "Gate", "-p", "ENV=prod", "job/a/1"},
		},
		{
			tool:    "jenkins_job_action",
			args:    map[string]any{"job": "my-job", "action": "description", "description": "updated"},
			wantHas: []string{"job", "--description", "updated", "--json", "my-job"},
		},
		{
			tool:    "jenkins_job_action",
			args:    map[string]any{"job": "my-job", "action": "wipe-workspace"},
			wantHas: []string{"job", "--wipe-workspace", "--json", "my-job"},
		},
		{
			tool:    "jenkins_job_action",
			args:    map[string]any{"job": "my-org", "action": "scan"},
			wantHas: []string{"job", "--scan", "--json", "my-org"},
		},
		{
			tool:    "jenkins_agent_action",
			args:    map[string]any{"name": "node-1", "action": "set-config", "xml_data": "<slave/>"},
			wantHas: []string{"agents", "--set-config", "node-1", "--xml-data", "<slave/>", "--json"},
		},
		{
			tool:    "jenkins_view_action",
			args:    map[string]any{"view": "Main", "action": "set-config", "xml_data": "<hudson.model.ListView/>"},
			wantHas: []string{"views", "--set-config", "Main", "--xml-data", "<hudson.model.ListView/>", "--json"},
		},
		{
			tool:    "jenkins_system_action",
			args:    map[string]any{"action": "restart"},
			wantHas: []string{"system", "--restart", "--json"},
		},
		{
			tool:    "jenkins_system_action",
			args:    map[string]any{"action": "reload"},
			wantHas: []string{"system", "--reload", "--json"},
		},
		{
			tool:    "jenkins_doctor",
			args:    map[string]any{},
			wantHas: []string{"doctor", "--json"},
		},
		{
			tool:    "jenkins_doctor",
			args:    map[string]any{"build": "job/a/1"},
			wantHas: []string{"doctor", "--json", "job/a/1"},
		},
		{
			tool:    "jenkins_profile_action",
			args:    map[string]any{"action": "use", "name": "staging"},
			wantHas: []string{"profiles", "use", "--json", "staging"},
		},
		{
			tool:    "jenkins_profile_action",
			args:    map[string]any{"action": "delete", "name": "old"},
			wantHas: []string{"profiles", "delete", "--json", "old"},
		},
		{
			tool:    "jenkins_profile_action",
			args:    map[string]any{"action": "use"},
			wantErr: true,
		},
		{
			tool:    "jenkins_profile_action",
			args:    map[string]any{"action": "bogus", "name": "x"},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		td, ok := toolsByName[tc.tool]
		if !ok {
			t.Fatalf("missing tool %q", tc.tool)
		}
		args, _, err := td.BuildArgs(tc.args)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("%s(%v): expected error, got args %v", tc.tool, tc.args, args)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s(%v): unexpected error: %v", tc.tool, tc.args, err)
		}
		joined := strings.Join(args, " ")
		for _, want := range tc.wantHas {
			if !strings.Contains(joined, want) {
				t.Fatalf("%s(%v): args %q missing %q", tc.tool, tc.args, joined, want)
			}
		}
	}
}
