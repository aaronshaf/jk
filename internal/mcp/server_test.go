package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

func sendRPC(t *testing.T, srv *Server, requests ...string) []map[string]any {
	t.Helper()
	in := strings.NewReader(strings.Join(requests, "\n") + "\n")
	var out bytes.Buffer
	if err := srv.Serve(context.Background(), in, &out); err != nil {
		t.Fatalf("Serve error: %v", err)
	}
	var msgs []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("invalid JSON line %q: %v", line, err)
		}
		msgs = append(msgs, m)
	}
	return msgs
}

func TestInitializeAndToolsList(t *testing.T) {
	srv := NewServer("1.2.3", nil)
	msgs := sendRPC(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-07-28"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"events/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":5,"method":"prompts/list"}`,
	)
	if len(msgs) != 5 {
		t.Fatalf("got %d responses, want 5", len(msgs))
	}
	initRes := msgs[0]["result"].(map[string]any)
	if initRes["protocolVersion"] != "2026-07-28" {
		t.Fatalf("protocolVersion = %v, want 2026-07-28", initRes["protocolVersion"])
	}
	caps := initRes["capabilities"].(map[string]any)
	exts := caps["extensions"].(map[string]any)
	if _, ok := exts["io.modelcontextprotocol/events"]; !ok {
		t.Fatalf("missing io.modelcontextprotocol/events capability")
	}

	tools := msgs[1]["result"].(map[string]any)["tools"].([]any)
	if len(tools) < 35 {
		t.Fatalf("expected >= 35 tools, got %d", len(tools))
	}
	firstTool := tools[0].(map[string]any)
	if firstTool["outputSchema"] == nil {
		t.Fatalf("expected outputSchema on tool %v", firstTool["name"])
	}

	evTypes := msgs[2]["result"].(map[string]any)["eventTypes"].([]any)
	if len(evTypes) != 6 {
		t.Fatalf("expected 6 event types, got %d", len(evTypes))
	}
}

func TestReadOnlyModeBlocksMutations(t *testing.T) {
	srv := NewServer("1.2.3", func(_ context.Context, args []string, _, _ string) (string, string, int) {
		return `{"version":"2.580.3"}`, "", 0
	}, WithReadOnly(true))

	msgs := sendRPC(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"jenkins_stop","arguments":{"build":"pipelines/a/1"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"jenkins_server","arguments":{}}}`,
	)
	byID := map[int]map[string]any{}
	for _, m := range msgs {
		if id, ok := m["id"].(float64); ok {
			byID[int(id)] = m
		}
	}
	tools := byID[1]["result"].(map[string]any)["tools"].([]any)
	for _, raw := range tools {
		name := raw.(map[string]any)["name"].(string)
		if name == "jenkins_stop" || name == "jenkins_trigger" || name == "jenkins_api" {
			t.Fatalf("mutating tool %q should be hidden in --read-only mode", name)
		}
	}
	if byID[2]["error"] == nil {
		t.Fatalf("expected error calling jenkins_stop in read-only mode")
	}
	res := byID[3]["result"].(map[string]any)
	if res["isError"] != false {
		t.Fatalf("expected jenkins_server to succeed in read-only mode: %v", res)
	}
}

func TestEventsPollAndStream(t *testing.T) {
	var mu sync.Mutex
	pollNum := 0
	runner := func(_ context.Context, args []string, _, _ string) (string, string, int) {
		mu.Lock()
		pollNum++
		n := pollNum
		mu.Unlock()
		if n == 1 {
			return `[{"id":"1","result":"SUCCESS","state":"FINISHED","url":"http://127.0.0.1/job/demo/1/"}]`, "", 0
		}
		return `[{"id":"2","result":"FAILURE","state":"FINISHED","url":"http://127.0.0.1/job/demo/2/"},{"id":"1","result":"SUCCESS","state":"FINISHED","url":"http://127.0.0.1/job/demo/1/"}]`, "", 0
	}

	srv := NewServer("1.2.3", runner, WithPollInterval(10*time.Millisecond))

	// First poll establishes baseline cursor (0 events).
	msgs := sendRPC(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"jenkins.build.failed","input":{"job":"pipelines/demo"}}}`,
	)
	r1 := msgs[0]["result"].(map[string]any)
	if len(r1["events"].([]any)) != 0 {
		t.Fatalf("baseline poll should emit 0 events, got %v", r1["events"])
	}
	cursor := r1["cursor"].(string)
	if cursor == "" {
		t.Fatalf("baseline poll returned empty cursor")
	}

	// Second poll sees build #2 FAILURE and emits 1 event.
	req2, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "events/poll",
		"params": map[string]any{
			"name":   "jenkins.build.failed",
			"input":  map[string]any{"job": "pipelines/demo"},
			"cursor": cursor,
		},
	})
	msgs2 := sendRPC(t, srv, string(req2))
	r2 := msgs2[0]["result"].(map[string]any)
	evts := r2["events"].([]any)
	if len(evts) != 1 {
		t.Fatalf("second poll expected 1 failure event, got %d: %v", len(evts), evts)
	}
	ev0 := evts[0].(map[string]any)
	if ev0["name"] != "jenkins.build.failed" {
		t.Fatalf("event name = %v, want jenkins.build.failed", ev0["name"])
	}
}

func TestCodeModeResourcesAndPrompts(t *testing.T) {
	srv := NewServer("1.2.3", nil)
	msgs := sendRPC(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"jenkins://schema/types.d.ts"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"jenkins://schema/tools.json"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"prompts/get","params":{"name":"diagnose-failure","arguments":{"build":"pipelines/app/7"}}}`,
	)
	byID := map[int]map[string]any{}
	for _, m := range msgs {
		if id, ok := m["id"].(float64); ok {
			byID[int(id)] = m
		}
	}
	dts := byID[1]["result"].(map[string]any)["contents"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(dts, "declare namespace jenkins") {
		t.Fatalf("types.d.ts missing namespace: %s", dts)
	}
	toolsJSON := byID[2]["result"].(map[string]any)["contents"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(toolsJSON, "jenkins.build.completed") {
		t.Fatalf("tools.json missing event types: %s", toolsJSON)
	}
	prompt := byID[3]["result"].(map[string]any)["messages"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string)
	if !strings.Contains(prompt, "pipelines/app/7") {
		t.Fatalf("prompt missing build arg: %s", prompt)
	}
}

func TestCompletionsProgressAndLogging(t *testing.T) {
	runner := func(_ context.Context, args []string, _, _ string) (string, string, int) {
		if len(args) > 0 && args[0] == "jobs" {
			return `[{"name":"passing-pipeline","fullName":"passing-pipeline"},{"name":"param-pipeline","fullName":"param-pipeline"}]`, "", 0
		}
		return `{"version":"2.580.3"}`, "", 0
	}
	srv := NewServer("1.2.3", runner)
	msgs := sendRPC(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"logging/setLevel","params":{"level":"debug"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"completion/complete","params":{"ref":{"type":"ref/prompt","name":"triage-job"},"argument":{"name":"job","value":"par"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"jenkins_server","arguments":{},"_meta":{"progressToken":"tok-1"}}}`,
	)

	var gotProgress, gotLog, gotComplete bool
	for _, m := range msgs {
		if method, ok := m["method"].(string); ok {
			if method == "notifications/progress" {
				gotProgress = true
			}
			if method == "notifications/message" {
				gotLog = true
			}
		}
		if id, ok := m["id"].(float64); ok && int(id) == 2 {
			comp := m["result"].(map[string]any)["completion"].(map[string]any)
			vals := comp["values"].([]any)
			if len(vals) == 1 && vals[0] == "param-pipeline" {
				gotComplete = true
			}
		}
	}
	if !gotComplete {
		t.Fatalf("expected completion/complete to match param-pipeline, msgs=%v", msgs)
	}
	if !gotProgress {
		t.Fatalf("expected notifications/progress for _meta.progressToken, msgs=%v", msgs)
	}
	if !gotLog {
		t.Fatalf("expected notifications/message when logLevel=debug, msgs=%v", msgs)
	}
}
