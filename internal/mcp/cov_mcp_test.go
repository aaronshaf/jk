package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

type covBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (c *covBuf) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.b.Write(p)
}

func (c *covBuf) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.b.String()
}

func covByID(msgs []map[string]any) map[int]map[string]any {
	out := map[int]map[string]any{}
	for _, m := range msgs {
		if id, ok := m["id"].(float64); ok {
			out[int(id)] = m
		}
	}
	return out
}

func covRunner(stdout, stderr string, code int) Runner {
	return func(context.Context, []string, string, string) (string, string, int) {
		return stdout, stderr, code
	}
}

// covSeq returns outs[i] on the i-th call, repeating the last one afterwards.
func covSeq(outs ...string) Runner {
	var mu sync.Mutex
	n := 0
	return func(context.Context, []string, string, string) (string, string, int) {
		mu.Lock()
		defer mu.Unlock()
		i := n
		if i >= len(outs) {
			i = len(outs) - 1
		}
		n++
		return outs[i], "", 0
	}
}

func covBuild(id, state, result string) string {
	res := "null"
	if result != "" {
		res = fmt.Sprintf("%q", result)
	}
	return fmt.Sprintf(`{"id":%q,"state":%q,"result":%s,"durationInMillis":10,"url":"http://j/%s"}`, id, state, res, id)
}

func covList(items ...string) string {
	return "[" + strings.Join(items, ",") + "]"
}

func covPoll(t *testing.T, s *Server, name string, input map[string]any, cursor string) eventsPollResult {
	t.Helper()
	res, err := s.events.poll(context.Background(), name, input, cursor, 0)
	if err != nil {
		t.Fatalf("poll %s: %v", name, err)
	}
	return res
}

func covPollErr(t *testing.T, s *Server, name string, input map[string]any, cursor string) error {
	t.Helper()
	_, err := s.events.poll(context.Background(), name, input, cursor, 0)
	if err == nil {
		t.Fatalf("poll %s: expected error", name)
	}
	return err
}

func covCursor(t *testing.T, cursor, name string) eventCursor {
	t.Helper()
	c, err := decodeCursor(cursor, name)
	if err != nil || c == nil {
		t.Fatalf("decode cursor for %s: c=%v err=%v", name, c, err)
	}
	return *c
}

func covBuildArgs(name string, args map[string]any) ([]string, error) {
	for _, td := range registeredTools() {
		if td.Name == name {
			cli, _, err := td.BuildArgs(args)
			return cli, err
		}
	}
	return nil, fmt.Errorf("tool %q not registered", name)
}

func covCall(id int, tool, args string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, id, tool, args)
}

func covComplete(id int, arg, value string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"completion/complete","params":{"ref":{"type":"ref/prompt","name":"x"},"argument":{"name":%q,"value":%q}}}`, id, arg, value)
}

func covWaitFor(t *testing.T, buf *covBuf, substr string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(buf.String(), substr) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %q; output: %s", substr, buf.String())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestCovBuildArgs(t *testing.T) {
	cases := []struct {
		tool    string
		args    map[string]any
		wantErr bool
	}{
		// tools.go
		{"jenkins_build", nil, true},
		{"jenkins_build", map[string]any{"build": "p/1", "info": true}, false},
		{"jenkins_builds", nil, true},
		{"jenkins_builds", map[string]any{"job": "p", "limit": 5}, false},
		{"jenkins_builds", map[string]any{"job": "p"}, false},
		{"jenkins_failures", nil, true},
		{"jenkins_failures", map[string]any{"build": "b", "shallow": true, "smart": true}, false},
		{"jenkins_failures", map[string]any{"build": "b", "tail": 3}, false},
		{"jenkins_failures", map[string]any{"build": "b", "grep": "x"}, false},
		{"jenkins_failures", map[string]any{"build": "b", "full": true}, false},
		{"jenkins_failures", map[string]any{"build": "b"}, false},
		{"jenkins_console", nil, true},
		{"jenkins_console", map[string]any{"build": "b", "classic": true}, false},
		{"jenkins_console", map[string]any{"build": "b", "node_id": "n"}, false},
		{"jenkins_console", map[string]any{"build": "b"}, false},
		{"jenkins_tests", nil, true},
		{"jenkins_tests", map[string]any{"build": "b", "failed": true}, false},
		{"jenkins_artifacts", nil, true},
		{"jenkins_artifacts", map[string]any{"build": "b"}, false},
		{"jenkins_stages", nil, true},
		{"jenkins_stages", map[string]any{"build": "b"}, false},
		{"jenkins_jobs", nil, false},
		{"jenkins_jobs", map[string]any{"folder": "f"}, false},
		{"jenkins_job", nil, true},
		{"jenkins_job", map[string]any{"job": "j", "config": true}, false},
		{"jenkins_job", map[string]any{"job": "j"}, false},
		{"jenkins_queue", nil, false},
		{"jenkins_agents", nil, false},
		{"jenkins_views", nil, false},
		{"jenkins_plugins", nil, false},
		{"jenkins_plugins", map[string]any{"updates": true}, false},
		{"jenkins_server", nil, false},
		{"jenkins_inputs", nil, true},
		{"jenkins_inputs", map[string]any{"build": "b"}, false},
		{"jenkins_profiles", nil, false},
		{"jenkins_trigger", nil, true},
		{"jenkins_trigger", map[string]any{"job": "j", "params": map[string]any{"a": 1, "b": "x"}, "wait_complete": true}, false},
		{"jenkins_trigger", map[string]any{"job": "j", "wait": true}, false},
		{"jenkins_trigger", map[string]any{"job": "j"}, false},
		{"jenkins_stop", nil, true},
		{"jenkins_stop", map[string]any{"build": "b"}, false},
		{"jenkins_retrigger", nil, true},
		{"jenkins_retrigger", map[string]any{"build": "b", "stage": "s"}, false},
		{"jenkins_retrigger", map[string]any{"build": "b"}, false},
		{"jenkins_input_action", nil, true},
		{"jenkins_input_action", map[string]any{"build": "b", "input_id": "i"}, true},
		{"jenkins_input_action", map[string]any{"build": "b", "input_id": "i", "action": "proceed"}, false},
		{"jenkins_input_action", map[string]any{"build": "b", "input_id": "i", "action": "abort"}, false},
		{"jenkins_input_action", map[string]any{"build": "b", "input_id": "i", "action": "bogus"}, true},
		{"jenkins_queue_cancel", nil, true},
		{"jenkins_queue_cancel", map[string]any{"id": 0}, true},
		{"jenkins_queue_cancel", map[string]any{"id": -1}, true},
		{"jenkins_queue_cancel", map[string]any{"id": 5}, false},
		{"jenkins_queue_cancel", map[string]any{"id": "7"}, false},
		{"jenkins_api", nil, true},
		{"jenkins_api", map[string]any{"method": "get"}, true},
		{"jenkins_api", map[string]any{"method": "get", "path": "/api/json", "tree": "jobs[name]", "depth": 2, "data": "{}", "content_type": "application/json"}, false},
		{"jenkins_api", map[string]any{"method": "post", "path": "/x"}, false},
		// tools_extra.go
		{"jenkins_stage_log", nil, true},
		{"jenkins_stage_log", map[string]any{"build": "b", "node_id": "n"}, false},
		{"jenkins_agent", nil, true},
		{"jenkins_agent", map[string]any{"name": "a", "config": true}, false},
		{"jenkins_agent", map[string]any{"name": "a"}, false},
		{"jenkins_label", nil, true},
		{"jenkins_label", map[string]any{"label": "linux"}, false},
		{"jenkins_view", nil, true},
		{"jenkins_view", map[string]any{"name": "v"}, false},
		{"jenkins_users", nil, false},
		{"jenkins_users", map[string]any{"me": true}, false},
		{"jenkins_users", map[string]any{"user_id": "u"}, false},
		{"jenkins_credentials", nil, false},
		{"jenkins_load", nil, false},
		{"jenkins_build_action", nil, true},
		{"jenkins_build_action", map[string]any{"build": "b"}, true},
		{"jenkins_build_action", map[string]any{"build": "b", "action": "description", "description": "d"}, false},
		{"jenkins_build_action", map[string]any{"build": "b", "action": "keep-log"}, false},
		{"jenkins_build_action", map[string]any{"build": "b", "action": "delete"}, false},
		{"jenkins_build_action", map[string]any{"build": "b", "action": "term"}, false},
		{"jenkins_build_action", map[string]any{"build": "b", "action": "kill"}, false},
		{"jenkins_build_action", map[string]any{"build": "b", "action": "bogus"}, true},
		{"jenkins_job_action", nil, true},
		{"jenkins_job_action", map[string]any{"action": "create", "name": "n"}, false},
		{"jenkins_job_action", map[string]any{"action": "create", "name": "n", "folder": "f", "xml_data": "<x/>"}, false},
		{"jenkins_job_action", map[string]any{"action": "copy", "name": "n", "copy_from": "src"}, false},
		{"jenkins_job_action", map[string]any{"action": "copy", "name": "n", "copy_from": "src", "folder": "f"}, false},
		{"jenkins_job_action", map[string]any{"action": "set-config", "job": "j", "xml_data": "<x/>"}, false},
		{"jenkins_job_action", map[string]any{"action": "rename", "job": "j", "name": "k"}, false},
		{"jenkins_job_action", map[string]any{"action": "enable", "job": "j"}, false},
		{"jenkins_job_action", map[string]any{"action": "disable", "job": "j"}, false},
		{"jenkins_job_action", map[string]any{"action": "delete", "job": "j"}, false},
		{"jenkins_job_action", map[string]any{"action": "bogus"}, true},
		{"jenkins_agent_action", nil, true},
		{"jenkins_agent_action", map[string]any{"name": "a", "action": "toggle-offline", "message": "m"}, false},
		{"jenkins_agent_action", map[string]any{"name": "a", "action": "toggle-offline"}, false},
		{"jenkins_agent_action", map[string]any{"name": "a", "action": "launch"}, false},
		{"jenkins_agent_action", map[string]any{"name": "a", "action": "delete"}, false},
		{"jenkins_agent_action", map[string]any{"name": "a", "action": "bogus"}, true},
		{"jenkins_agent_action", map[string]any{"action": "launch"}, true},
		{"jenkins_view_action", nil, true},
		{"jenkins_view_action", map[string]any{"view": "v", "action": "create"}, false},
		{"jenkins_view_action", map[string]any{"view": "v", "action": "delete"}, false},
		{"jenkins_view_action", map[string]any{"view": "v", "action": "add-job", "job": "j"}, false},
		{"jenkins_view_action", map[string]any{"view": "v", "action": "remove-job", "job": "j"}, false},
		{"jenkins_view_action", map[string]any{"view": "v", "action": "bogus"}, true},
		{"jenkins_system_action", nil, true},
		{"jenkins_system_action", map[string]any{"action": "quiet-down", "reason": "r"}, false},
		{"jenkins_system_action", map[string]any{"action": "quiet-down"}, false},
		{"jenkins_system_action", map[string]any{"action": "cancel-quiet-down"}, false},
		{"jenkins_system_action", map[string]any{"action": "safe-restart"}, false},
		{"jenkins_system_action", map[string]any{"action": "bogus"}, true},
		{"jenkins_plugin_install", nil, true},
		{"jenkins_plugin_install", map[string]any{"plugin": "git"}, false},
		// tools_100.go
		{"jenkins_wfapi_runs", nil, true},
		{"jenkins_wfapi_runs", map[string]any{"job": "j"}, false},
		{"jenkins_changes", nil, true},
		{"jenkins_changes", map[string]any{"build": "b"}, false},
		{"jenkins_fingerprint", nil, true},
		{"jenkins_fingerprint", map[string]any{"md5": "abc"}, false},
		{"jenkins_create_folder", nil, true},
		{"jenkins_create_folder", map[string]any{"name": "n"}, false},
		{"jenkins_create_folder", map[string]any{"name": "n", "parent": "p"}, false},
		{"jenkins_script", nil, true},
		{"jenkins_script", map[string]any{"script": "println 1"}, false},
		{"jenkins_stage_detail", nil, true},
		{"jenkins_stage_detail", map[string]any{"build": "b"}, true},
		{"jenkins_stage_detail", map[string]any{"build": "b", "node_id": "n"}, false},
		{"jenkins_last_build_number", nil, true},
		{"jenkins_last_build_number", map[string]any{"job": "j"}, false},
		{"jenkins_last_build_number", map[string]any{"job": "j", "alias": "lastSuccessfulBuild"}, false},
		{"jenkins_agent_log", nil, true},
		{"jenkins_agent_log", map[string]any{"name": "a"}, false},
		{"jenkins_credential_domains", nil, false},
		{"jenkins_view_config", nil, true},
		{"jenkins_view_config", map[string]any{"name": "v"}, false},
	}
	for i, tc := range cases {
		t.Run(fmt.Sprintf("%03d_%s", i, tc.tool), func(t *testing.T) {
			cli, err := covBuildArgs(tc.tool, tc.args)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if !tc.wantErr && len(cli) == 0 {
				t.Fatalf("expected CLI args")
			}
		})
	}
}

func TestCovArgHelpers(t *testing.T) {
	if got := strArg(map[string]any{"x": 42}, "x"); got != "42" {
		t.Fatalf("strArg numeric = %q", got)
	}
	if got := strArg(map[string]any{"x": nil}, "x"); got != "" {
		t.Fatalf("strArg nil = %q", got)
	}
	if boolArg(map[string]any{"x": "yes"}, "x") {
		t.Fatalf("boolArg non-bool should be false")
	}
	if boolArg(map[string]any{"x": nil}, "x") {
		t.Fatalf("boolArg nil should be false")
	}
	for _, tc := range []struct {
		v    any
		want int
	}{
		{nil, 0}, {3.0, 3}, {4, 4}, {" 5 ", 5}, {"nope", 0}, {true, 0},
	} {
		if got := intArg(map[string]any{"x": tc.v}, "x"); got != tc.want {
			t.Fatalf("intArg(%v) = %d, want %d", tc.v, got, tc.want)
		}
	}
	if got := intArg(map[string]any{}, "x"); got != 0 {
		t.Fatalf("intArg missing = %d", got)
	}
	got := appendSortedParams([]string{"x"}, map[string]any{"b": 2, "a": " v "})
	want := []string{"x", "-p", "a=v", "-p", "b=2"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("appendSortedParams = %v, want %v", got, want)
	}
}

func TestCovRPCEnvelopeAndDispatch(t *testing.T) {
	srv := NewServer("1.0.0", nil)
	msgs := sendRPC(t, srv,
		`{bad`,
		`{"jsonrpc":"1.0","id":1,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":2}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":"oops"}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":99}}`,
		`{"jsonrpc":"2.0","id":4,"method":"no/such"}`,
		`{"jsonrpc":"2.0","id":5,"method":"resources/templates/list"}`,
		`{"jsonrpc":"2.0","id":6,"method":"events/poll","params":{"input":{}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"events/stream","params":{}}`,
		`{"jsonrpc":"2.0","id":8,"method":"events/poll","params":{"name":"nope"}}`,
		`{"jsonrpc":"2.0","id":9,"method":"prompts/get","params":{"name":""}}`,
		`{"jsonrpc":"2.0","id":10,"method":"prompts/get","params":{"name":"nope"}}`,
		`{"jsonrpc":"2.0","id":11,"method":"logging/setLevel","params":{}}`,
		`{"jsonrpc":"2.0","id":12,"method":"logging/setLevel","params":{"level":"bogus"}}`,
		`{"jsonrpc":"2.0","id":13,"method":"resources/read","params":{}}`,
		`{"jsonrpc":"2.0","id":14,"method":"resources/read","params":{"uri":"http://x"}}`,
		`{"jsonrpc":"2.0","id":15,"method":"resources/unsubscribe","params":{}}`,
		`{"jsonrpc":"2.0","id":16,"method":"resources/subscribe","params":"x"}`,
		`{"jsonrpc":"2.0","id":17,"method":"tools/call","params":"x"}`,
		`{"jsonrpc":"2.0","id":18,"method":"tools/call","params":{"name":"nope"}}`,
		`{"jsonrpc":"2.0","id":19,"method":"tools/call","params":{"name":"jenkins_build","arguments":{}}}`,
	)
	byID := covByID(msgs)

	wantCodes := map[int]float64{
		1: -32600, 2: -32600, 4: -32601, 6: -32602, 7: -32602, 8: -32002,
		9: -32602, 10: -32602, 11: -32602, 12: -32602, 13: -32602, 14: -32002,
		15: -32602, 16: -32602, 17: -32602, 18: -32602, 19: -32602,
	}
	for id, code := range wantCodes {
		e, ok := byID[id]["error"].(map[string]any)
		if !ok {
			t.Fatalf("id %d: expected error, got %v", id, byID[id])
		}
		if e["code"] != code {
			t.Fatalf("id %d: code = %v, want %v", id, e["code"], code)
		}
	}
	if byID[3]["result"] == nil {
		t.Fatalf("ping should return a result")
	}
	if byID[5]["result"].(map[string]any)["resourceTemplates"] == nil {
		t.Fatalf("resources/templates/list missing resourceTemplates")
	}
	foundParseErr := false
	for _, m := range msgs {
		if m["id"] == nil {
			if e, ok := m["error"].(map[string]any); ok && e["code"] == float64(-32700) {
				foundParseErr = true
			}
		}
	}
	if !foundParseErr {
		t.Fatalf("expected parse error with null id, got %v", msgs)
	}
}

func TestCovInitializeVariants(t *testing.T) {
	ro := NewServer("", nil, WithReadOnly(true), nil)
	msgs := sendRPC(t, ro, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"bogus"}}`)
	res := msgs[0]["result"].(map[string]any)
	if res["protocolVersion"] != defaultProtocolVersion {
		t.Fatalf("protocolVersion = %v", res["protocolVersion"])
	}
	if !strings.Contains(res["instructions"].(string), "Read-only mode") {
		t.Fatalf("read-only instructions missing: %v", res["instructions"])
	}
	if info := res["serverInfo"].(map[string]any); info["version"] != "dev" {
		t.Fatalf("serverInfo.version = %v, want dev", info["version"])
	}
}

func TestCovWithNowAndNilRunner(t *testing.T) {
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var mu sync.Mutex
	n := 0
	run := func(context.Context, []string, string, string) (string, string, int) {
		mu.Lock()
		defer mu.Unlock()
		n++
		if n == 1 {
			return `[]`, "", 0
		}
		return `[{"id":"1","state":"FINISHED","result":"SUCCESS","url":"u"}]`, "", 0
	}
	srv := NewServer("", run,
		WithNow(func() time.Time { return fixed }),
		WithNow(nil),
		WithPollInterval(0),
	)
	base := covPoll(t, srv, eventBuildCompleted, map[string]any{"job": "p"}, "")
	res := covPoll(t, srv, eventBuildCompleted, map[string]any{"job": "p"}, base.Cursor)
	if len(res.Events) != 1 || res.Events[0].Timestamp != "2026-01-02T03:04:05Z" {
		t.Fatalf("WithNow not applied: %+v", res.Events)
	}

	nilRun := NewServer("", nil)
	msgs := sendRPC(t, nilRun, covCall(1, "jenkins_server", "{}"))
	r := covByID(msgs)[1]["result"].(map[string]any)
	if r["isError"] != true {
		t.Fatalf("nil runner should error: %v", r)
	}
	if !strings.Contains(r["content"].([]any)[0].(map[string]any)["text"].(string), "runner not configured") {
		t.Fatalf("unexpected nil runner text: %v", r)
	}
}

func TestCovToolsCallVariants(t *testing.T) {
	cases := []struct {
		name       string
		run        Runner
		req        string
		wantCode   float64
		wantErr    bool
		wantText   string
		wantStruct bool
		wantKey    string
	}{
		{name: "stderr is error text", run: covRunner("", "bad thing", 2), req: covCall(1, "jenkins_server", "{}"), wantErr: true, wantText: "bad thing"},
		{name: "no output falls back to exit code", run: covRunner("", "", 3), req: covCall(1, "jenkins_server", "{}"), wantErr: true, wantText: "command exited with code 3"},
		{name: "stdout used when stderr empty", run: covRunner("from stdout", "", 4), req: covCall(1, "jenkins_server", "{}"), wantErr: true, wantText: "from stdout"},
		{name: "plain text is not structured", run: covRunner("plain text", "", 0), req: covCall(1, "jenkins_server", "{}"), wantText: "plain text"},
		{name: "array wrapped as items", run: covRunner("[1,2]", "", 0), req: covCall(1, "jenkins_server", "{}"), wantStruct: true, wantKey: "items", wantText: "[1,2]"},
		{name: "failures exit 1 is data", run: covRunner(`{"failures":[]}`, "", 1), req: covCall(1, "jenkins_failures", `{"build":"p/1"}`), wantStruct: true, wantText: `{"failures":[]}`},
		{name: "exit 1 on other tools is error", run: covRunner("", "", 1), req: covCall(1, "jenkins_server", "{}"), wantErr: true, wantText: "command exited with code 1"},
		{name: "panic becomes RPC error", run: func(context.Context, []string, string, string) (string, string, int) { panic("boom") }, req: covCall(1, "jenkins_server", "{}"), wantCode: -32603},
		{name: "missing runner reports not configured", run: nil, req: covCall(1, "jenkins_server", "{}"), wantErr: true, wantText: "runner not configured"},
		{name: "absent arguments are allowed", run: covRunner(`{"v":1}`, "", 0), req: `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"jenkins_server"}}`, wantStruct: true, wantText: `{"v":1}`},
		{name: "non-object params rejected", run: nil, req: `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":"x"}`, wantCode: -32602},
		{name: "unknown tool rejected", run: nil, req: covCall(1, "jenkins_nope", "{}"), wantCode: -32602},
		{name: "bad args rejected", run: nil, req: covCall(1, "jenkins_build", "{}"), wantCode: -32602},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := NewServer("1.0.0", tc.run)
			m := covByID(sendRPC(t, srv, tc.req))[1]
			if tc.wantCode != 0 {
				e, ok := m["error"].(map[string]any)
				if !ok || e["code"] != tc.wantCode {
					t.Fatalf("want error code %v, got %v", tc.wantCode, m)
				}
				return
			}
			if m["error"] != nil {
				t.Fatalf("unexpected RPC error: %v", m["error"])
			}
			res := m["result"].(map[string]any)
			if res["isError"] != tc.wantErr {
				t.Fatalf("isError = %v, want %v (%v)", res["isError"], tc.wantErr, res)
			}
			if tc.wantText != "" {
				text := res["content"].([]any)[0].(map[string]any)["text"]
				if text != tc.wantText {
					t.Fatalf("text = %q, want %q", text, tc.wantText)
				}
			}
			sc, hasStruct := res["structuredContent"]
			if hasStruct != tc.wantStruct {
				t.Fatalf("structuredContent present = %v, want %v", hasStruct, tc.wantStruct)
			}
			if tc.wantKey != "" {
				if _, ok := sc.(map[string]any)[tc.wantKey]; !ok {
					t.Fatalf("structuredContent missing %q: %v", tc.wantKey, sc)
				}
			}
		})
	}
}

func TestCovCancelInFlight(t *testing.T) {
	srv := NewServer("1.0.0", func(ctx context.Context, _ []string, _, _ string) (string, string, int) {
		<-ctx.Done()
		return "", "cancelled", 130
	})
	msgs := sendRPC(t, srv,
		covCall(7, "jenkins_server", "{}"),
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":7}}`,
	)
	res := covByID(msgs)[7]["result"].(map[string]any)
	if res["isError"] != true {
		t.Fatalf("cancelled call should be isError: %v", res)
	}
}

func TestCovSubscriptions(t *testing.T) {
	var mu sync.Mutex
	srv := NewServer("1.0.0", func(_ context.Context, args []string, _, _ string) (string, string, int) {
		if args[0] == "views" {
			return "", "boom", 2
		}
		return `{}`, "", 0
	})
	var reqs []string
	for i := 1; i <= maxSubscriptions; i++ {
		reqs = append(reqs, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"resources/subscribe","params":{"uri":"jenkins://server?n=%d"}}`, i, i))
	}
	reqs = append(reqs,
		`{"jsonrpc":"2.0","id":17,"method":"resources/subscribe","params":{"uri":"jenkins://server?n=17"}}`,
		`{"jsonrpc":"2.0","id":18,"method":"resources/subscribe","params":{"uri":"jenkins://server?n=1"}}`,
		`{"jsonrpc":"2.0","id":19,"method":"resources/unsubscribe","params":{"uri":"jenkins://server?n=1"}}`,
		`{"jsonrpc":"2.0","id":20,"method":"resources/subscribe","params":{"uri":"jenkins://server?n=17"}}`,
		`{"jsonrpc":"2.0","id":21,"method":"resources/subscribe","params":{}}`,
		`{"jsonrpc":"2.0","id":22,"method":"resources/subscribe","params":{"uri":"jenkins://views"}}`,
		`{"jsonrpc":"2.0","id":23,"method":"resources/unsubscribe","params":{}}`,
	)
	msgs := covByID(sendRPC(t, srv, reqs...))
	mu.Lock()
	defer mu.Unlock()
	if msgs[16]["error"] != nil {
		t.Fatalf("16th subscription should succeed: %v", msgs[16])
	}
	if msgs[17]["error"] == nil {
		t.Fatalf("17th subscription should hit the limit")
	}
	if msgs[18]["error"] != nil {
		t.Fatalf("re-subscribing an existing URI at the limit should succeed: %v", msgs[18])
	}
	if msgs[20]["error"] != nil {
		t.Fatalf("subscribe after unsubscribe should succeed: %v", msgs[20])
	}
	for _, id := range []int{21, 23} {
		if msgs[id]["error"] == nil {
			t.Fatalf("id %d: expected uri-required error", id)
		}
	}
	if msgs[22]["error"] == nil {
		t.Fatalf("subscribe to failing resource should error")
	}
}

func TestCovWatchSubscriptionEmitsUpdate(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := NewServer("1.0.0", func(_ context.Context, _ []string, _, _ string) (string, string, int) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return `{"v":1}`, "", 0
		}
		return `{"v":2}`, "", 0
	}, WithPollInterval(2*time.Millisecond))

	pr, pw := io.Pipe()
	out := &covBuf{}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(context.Background(), pr, out) }()
	if _, err := fmt.Fprintln(pw, `{"jsonrpc":"2.0","id":1,"method":"resources/subscribe","params":{"uri":"jenkins://server"}}`); err != nil {
		t.Fatal(err)
	}
	covWaitFor(t, out, `"notifications/resources/updated"`)
	_ = pw.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"uri":"jenkins://server"`) {
		t.Fatalf("update notification missing uri: %s", out.String())
	}
}

func TestCovWatchSubscriptionBacksOffOnReadError(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := NewServer("1.0.0", func(_ context.Context, _ []string, _, _ string) (string, string, int) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return `{"v":1}`, "", 0
		}
		return "", "down", 2
	}, WithPollInterval(2*time.Millisecond))

	pr, pw := io.Pipe()
	out := &covBuf{}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(context.Background(), pr, out) }()
	if _, err := fmt.Fprintln(pw, `{"jsonrpc":"2.0","id":1,"method":"resources/subscribe","params":{"uri":"jenkins://server"}}`); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		c := calls
		mu.Unlock()
		if c >= 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("watcher did not retry after read errors")
		}
		time.Sleep(2 * time.Millisecond)
	}
	_ = pw.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "notifications/resources/updated") {
		t.Fatalf("no update expected when reads fail: %s", out.String())
	}
}

func TestCovEventsStreamDirect(t *testing.T) {
	t.Run("concurrency limit", func(t *testing.T) {
		srv := NewServer("", nil)
		srv.activeStreams = maxConcurrentStreams
		_, rpcErr := srv.handleEventsStream(context.Background(), json.RawMessage(`{"name":"jenkins.queue.updated"}`))
		if rpcErr == nil {
			t.Fatalf("expected concurrent stream limit error")
		}
	})
	t.Run("poll error backs off until timeout", func(t *testing.T) {
		srv := NewServer("", covRunner("", "down", 2), WithPollInterval(time.Millisecond))
		res, rpcErr := srv.handleEventsStream(context.Background(), json.RawMessage(`{"name":"jenkins.build.failed","input":{"job":"p"},"timeoutMs":30}`))
		if rpcErr != nil {
			t.Fatalf("unexpected error: %v", rpcErr)
		}
		if res.(eventsStreamResult).EventCount != 0 {
			t.Fatalf("expected no events")
		}
	})
	t.Run("backoff capped at max", func(t *testing.T) {
		srv := NewServer("", covRunner("", "down", 2), WithPollInterval(3*time.Minute))
		if _, rpcErr := srv.handleEventsStream(context.Background(), json.RawMessage(`{"name":"jenkins.build.failed","input":{"job":"p"},"timeoutMs":30}`)); rpcErr != nil {
			t.Fatalf("unexpected error: %v", rpcErr)
		}
	})
	t.Run("poll cancelled by timeout", func(t *testing.T) {
		srv := NewServer("", func(ctx context.Context, _ []string, _, _ string) (string, string, int) {
			<-ctx.Done()
			return "", "cancelled", 130
		}, WithPollInterval(time.Millisecond))
		if _, rpcErr := srv.handleEventsStream(context.Background(), json.RawMessage(`{"name":"jenkins.build.failed","input":{"job":"p"},"timeoutMs":20}`)); rpcErr != nil {
			t.Fatalf("unexpected error: %v", rpcErr)
		}
	})
	t.Run("emits until maxEvents", func(t *testing.T) {
		srv := NewServer("", covSeq(
			covList(covBuild("1", "FINISHED", "SUCCESS")),
			covList(covBuild("1", "FINISHED", "SUCCESS"), covBuild("2", "FINISHED", "FAILURE")),
		), WithPollInterval(time.Millisecond))
		out := &covBuf{}
		srv.writer = out
		res, rpcErr := srv.handleEventsStream(context.Background(), json.RawMessage(`{"name":"jenkins.build.failed","input":{"job":"p"},"maxEvents":1}`))
		if rpcErr != nil {
			t.Fatalf("unexpected error: %v", rpcErr)
		}
		if res.(eventsStreamResult).EventCount != 1 {
			t.Fatalf("EventCount = %d, want 1", res.(eventsStreamResult).EventCount)
		}
		if !strings.Contains(out.String(), "notifications/events/event") {
			t.Fatalf("missing event notification: %s", out.String())
		}
	})
}

func TestCovEventsServerRPC(t *testing.T) {
	srv := NewServer("1.0.0", covRunner(`[]`, "", 0), WithPollInterval(time.Millisecond))
	mismatch := encodeCursor(eventCursor{Type: eventBuildStarted})
	msgs := covByID(sendRPC(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"jenkins.queue.updated","cursor":"`+mismatch+`"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"events/poll","params":{"name":"jenkins.queue.updated","cursor":"!!!"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"events/poll","params":{"name":"jenkins.queue.updated"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"events/stream","params":{"name":"jenkins.queue.updated","timeoutMs":5}}`,
	))
	if e, _ := msgs[1]["error"].(map[string]any); e == nil || e["code"] != float64(-32002) {
		t.Fatalf("cursor mismatch should be resource failure: %v", msgs[1])
	}
	if e, _ := msgs[2]["error"].(map[string]any); e == nil || e["code"] != float64(-32002) {
		t.Fatalf("bad cursor should be resource failure: %v", msgs[2])
	}
	if msgs[3]["error"] != nil {
		t.Fatalf("poll without input should succeed: %v", msgs[3])
	}
	if msgs[4]["error"] != nil {
		t.Fatalf("stream should end cleanly on timeout: %v", msgs[4])
	}
}

func TestCovCompletion(t *testing.T) {
	var profiles []map[string]string
	for i := 0; i < 60; i++ {
		profiles = append(profiles, map[string]string{"name": fmt.Sprintf("p%02d", i)})
	}
	pb, _ := json.Marshal(profiles)
	srv := NewServer("", covRunner(string(pb), "", 0))
	msgs := covByID(sendRPC(t, srv,
		covComplete(1, "profile", ""),
		covComplete(2, "profile", "P0"),
		covComplete(3, "other", "x"),
		`{"jsonrpc":"2.0","id":4,"method":"completion/complete","params":"x"}`,
	))
	comp := func(id int) map[string]any {
		return msgs[id]["result"].(map[string]any)["completion"].(map[string]any)
	}
	if c := comp(1); len(c["values"].([]any)) != 50 || c["total"] != float64(50) || c["hasMore"] != true {
		t.Fatalf("truncation wrong: %v", c)
	}
	if c := comp(2); len(c["values"].([]any)) != 10 || c["hasMore"] != false {
		t.Fatalf("case-insensitive prefix wrong: %v", c)
	}
	if c := comp(3); c["values"] == nil || len(c["values"].([]any)) != 0 {
		t.Fatalf("unknown argument should return empty values: %v", c)
	}
	if msgs[4]["error"] == nil {
		t.Fatalf("bad completion params should error")
	}

	jobs := NewServer("", covRunner(`[{"name":"plain"},{"name":"ignored","fullName":"f/x"}]`, "", 0))
	jm := covByID(sendRPC(t, jobs, covComplete(1, "job", ""), covComplete(2, "job", "F")))
	if vals := jm[1]["result"].(map[string]any)["completion"].(map[string]any)["values"].([]any); len(vals) != 2 {
		t.Fatalf("job values = %v", vals)
	}
	if vals := jm[2]["result"].(map[string]any)["completion"].(map[string]any)["values"].([]any); len(vals) != 1 || vals[0] != "f/x" {
		t.Fatalf("job prefix values = %v", vals)
	}

	for _, r := range []Runner{covRunner("", "down", 1), covRunner("nope", "", 0)} {
		s := NewServer("", r)
		for _, arg := range []string{"job", "profile"} {
			res := covByID(sendRPC(t, s, covComplete(1, arg, "")))[1]["result"].(map[string]any)
			if vals := res["completion"].(map[string]any)["values"].([]any); len(vals) != 0 {
				t.Fatalf("%s: expected empty values, got %v", arg, vals)
			}
		}
	}
}

func TestCovResourceURIs(t *testing.T) {
	var mu sync.Mutex
	var argsSeen [][]string
	var profilesSeen []string
	run := func(_ context.Context, args []string, _, profile string) (string, string, int) {
		mu.Lock()
		defer mu.Unlock()
		argsSeen = append(argsSeen, args)
		profilesSeen = append(profilesSeen, profile)
		return `{}`, "", 0
	}
	srv := NewServer("", run)
	ctx := context.Background()

	ok := []string{
		"jenkins://server", "jenkins://jobs", "jenkins://queue", "jenkins://agents",
		"jenkins://views", "jenkins://users", "jenkins://load", "jenkins://credentials",
		"jenkins://profiles",
		"jenkins://builds/team/app/12", "jenkins://builds/team/app/12/failures",
		"jenkins://builds/team/app/12/tests", "jenkins://builds/team/app/12/stages",
		"jenkins://builds/team/app/12/changes", "jenkins://jobs/team/app",
		"jenkins://schema/types.d.ts", "jenkins://schema/tools.json",
	}
	for _, uri := range ok {
		if _, _, err := srv.readResource(ctx, uri); err != nil {
			t.Fatalf("%s: %v", uri, err)
		}
	}
	mime, text, err := srv.readResource(ctx, "jenkins://schema/types.d.ts")
	if err != nil || mime != "text/plain" || !strings.Contains(text, "declare namespace jenkins") {
		t.Fatalf("types.d.ts: mime=%q err=%v", mime, err)
	}
	if _, text, _ := srv.readResource(ctx, "jenkins://schema/tools.json"); !strings.Contains(text, "eventTypes") {
		t.Fatalf("tools.json missing eventTypes")
	}

	foundBuild := false
	for _, a := range argsSeen {
		if len(a) > 0 && a[len(a)-1] == "pipelines/team/app/12" {
			foundBuild = true
		}
	}
	if !foundBuild {
		t.Fatalf("build locator not built from URI: %v", argsSeen)
	}

	if _, _, err := srv.readResource(ctx, "jenkins://server?profile=p1"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if last := profilesSeen[len(profilesSeen)-1]; last != "p1" {
		t.Fatalf("profile = %q, want p1", last)
	}
	mu.Unlock()

	for _, uri := range []string{
		"not a uri", "http://x", "jenkins://%zz", "jenkins://builds/12",
		"jenkins://builds/failures", "jenkins://builds/app/failures", "jenkins://builds/",
		"jenkins://jobs/", "jenkins://nope",
	} {
		if _, _, err := srv.readResource(ctx, uri); err == nil {
			t.Fatalf("%s: expected error", uri)
		}
	}

	failing := NewServer("", covRunner("", "boom", 2))
	if _, _, err := failing.readResource(ctx, "jenkins://server"); err == nil || err.Error() != "boom" {
		t.Fatalf("runner error not surfaced: %v", err)
	}
	if _, _, err := failing.readResource(ctx, "jenkins://builds/a/b/1"); err == nil {
		t.Fatalf("build runner error not surfaced")
	}
	tolerant := NewServer("", covRunner("", "", 1))
	if _, text, err := tolerant.readResource(ctx, "jenkins://server"); err != nil || text != "" {
		t.Fatalf("exit 1 should be tolerated: text=%q err=%v", text, err)
	}

	rpc := NewServer("", nil)
	msgs := covByID(sendRPC(t, rpc,
		`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"jenkins://nope"}}`,
	))
	if msgs[1]["error"] == nil || msgs[2]["error"] == nil {
		t.Fatalf("resources/read errors missing: %v", msgs)
	}
}

func TestCovPrompts(t *testing.T) {
	for _, tc := range []struct {
		name string
		args map[string]string
	}{
		{"diagnose-failure", map[string]string{"build": "p/1"}},
		{"triage-job", map[string]string{"job": "p"}},
		{"monitor-build", map[string]string{"build": "p/1"}},
	} {
		res, err := getPrompt(tc.name, tc.args)
		if err != nil || res["messages"] == nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if _, err := getPrompt(tc.name, map[string]string{}); err == nil {
			t.Fatalf("%s: missing argument should error", tc.name)
		}
	}
	if _, err := getPrompt("nope", nil); err == nil {
		t.Fatalf("unknown prompt should error")
	}
}

func TestCovEventEngineEdges(t *testing.T) {
	e := newEventEngine(nil, 0, nil)
	if e.pollInterval != defaultEventPollInterval || e.now == nil {
		t.Fatalf("defaults not applied: %+v", e)
	}
	_, stderr, code := e.run(context.Background(), nil, "", "")
	if code != 70 || stderr == "" {
		t.Fatalf("default runner = (%q, %d)", stderr, code)
	}

	s := NewServer("", covRunner("", "", 0))
	if _, err := s.events.poll(context.Background(), "nope", nil, "", 0); err == nil {
		t.Fatalf("unknown event type should error")
	}
	if _, err := decodeCursor("!!!", eventQueueUpdated); err == nil {
		t.Fatalf("bad base64 cursor should error")
	}
	bad := base64.RawURLEncoding.EncodeToString([]byte("{"))
	if _, err := decodeCursor(bad, eventQueueUpdated); err == nil {
		t.Fatalf("bad payload cursor should error")
	}
	ver := base64.RawURLEncoding.EncodeToString([]byte(`{"v":2,"t":"jenkins.queue.updated"}`))
	if _, err := decodeCursor(ver, eventQueueUpdated); err == nil {
		t.Fatalf("version mismatch should error")
	}
	if c, err := decodeCursor("  ", eventQueueUpdated); c != nil || err != nil {
		t.Fatalf("empty cursor should be nil, nil")
	}
}

func TestCovJobBuildEvents(t *testing.T) {
	job := map[string]any{"job": "pipelines/a"}

	t.Run("required job and runner and parse errors", func(t *testing.T) {
		s := NewServer("", covRunner("[]", "", 0))
		covPollErr(t, s, eventBuildStarted, map[string]any{}, "")
		covPollErr(t, s, eventBuildCompleted, map[string]any{}, "")
		fail := NewServer("", covRunner("", "down", 2))
		if err := covPollErr(t, fail, eventBuildFailed, job, ""); !strings.Contains(err.Error(), "down") {
			t.Fatalf("runner error not surfaced: %v", err)
		}
		bad := NewServer("", covRunner("nope", "", 0))
		covPollErr(t, bad, eventBuildStarted, job, "")
	})

	t.Run("started tracks cursor and skips bad ids", func(t *testing.T) {
		s := NewServer("", covSeq(
			covList(covBuild("5", "FINISHED", "SUCCESS")),
			covList(covBuild("5", "FINISHED", "SUCCESS"), covBuild("6", "RUNNING", ""), covBuild("abc", "FINISHED", "SUCCESS")),
			`[]`,
		))
		p1 := covPoll(t, s, eventBuildStarted, job, "")
		p2 := covPoll(t, s, eventBuildStarted, job, p1.Cursor)
		if len(p2.Events) != 1 || p2.Events[0].Data["build_number"] != 6 {
			t.Fatalf("started events = %+v", p2.Events)
		}
		p3 := covPoll(t, s, eventBuildStarted, job, p2.Cursor)
		if len(p3.Events) != 0 {
			t.Fatalf("no new builds should emit nothing")
		}
		if got := covCursor(t, p3.Cursor, eventBuildStarted).LastBuildNum; got != 6 {
			t.Fatalf("cursor LastBuildNum = %d, want 6", got)
		}
	})

	t.Run("completed waits for in-progress build", func(t *testing.T) {
		s := NewServer("", covSeq(
			covList(covBuild("1", "FINISHED", "SUCCESS")),
			covList(covBuild("1", "FINISHED", "SUCCESS"), covBuild("2", "RUNNING", "")),
			covList(covBuild("1", "FINISHED", "SUCCESS"), covBuild("2", "FINISHED", "SUCCESS")),
			covList(covBuild("1", "FINISHED", "SUCCESS"), covBuild("2", "FINISHED", "SUCCESS"), covBuild("3", "FINISHED", "UNKNOWN")),
		))
		p1 := covPoll(t, s, eventBuildCompleted, job, "")
		p2 := covPoll(t, s, eventBuildCompleted, job, p1.Cursor)
		if len(p2.Events) != 0 {
			t.Fatalf("in-progress build should not emit")
		}
		if got := covCursor(t, p2.Cursor, eventBuildCompleted).LastBuildNum; got != 1 {
			t.Fatalf("cursor should stay before in-progress build, got %d", got)
		}
		p3 := covPoll(t, s, eventBuildCompleted, job, p2.Cursor)
		if len(p3.Events) != 1 || p3.Events[0].Data["build_number"] != 2 {
			t.Fatalf("completion of build 2 not emitted: %+v", p3.Events)
		}
		p4 := covPoll(t, s, eventBuildCompleted, job, p3.Cursor)
		if len(p4.Events) != 0 {
			t.Fatalf("UNKNOWN latest build should not emit")
		}
		if got := covCursor(t, p4.Cursor, eventBuildCompleted).LastBuildNum; got != 2 {
			t.Fatalf("cursor after UNKNOWN = %d, want 2", got)
		}
	})

	t.Run("cursor never moves backwards", func(t *testing.T) {
		s := NewServer("", covSeq(
			covList(covBuild("5", "FINISHED", "SUCCESS")),
			`[]`,
		))
		p1 := covPoll(t, s, eventBuildStarted, job, "")
		p2 := covPoll(t, s, eventBuildStarted, job, p1.Cursor)
		if got := covCursor(t, p2.Cursor, eventBuildStarted).LastBuildNum; got != 5 {
			t.Fatalf("cursor = %d, want 5", got)
		}
	})

	t.Run("failed emits failure and unstable, holds cursor on in-progress", func(t *testing.T) {
		s := NewServer("", covSeq(
			covList(covBuild("1", "FINISHED", "SUCCESS")),
			covList(covBuild("1", "FINISHED", "SUCCESS"), covBuild("2", "FINISHED", "FAILURE"), covBuild("3", "FINISHED", "UNSTABLE"), covBuild("4", "RUNNING", "")),
			covList(covBuild("1", "FINISHED", "SUCCESS"), covBuild("2", "FINISHED", "FAILURE"), covBuild("3", "FINISHED", "UNSTABLE"), covBuild("4", "FINISHED", "FAILURE")),
		))
		p1 := covPoll(t, s, eventBuildFailed, job, "")
		p2 := covPoll(t, s, eventBuildFailed, job, p1.Cursor)
		if len(p2.Events) != 2 {
			t.Fatalf("want 2 failure events, got %d", len(p2.Events))
		}
		if got := covCursor(t, p2.Cursor, eventBuildFailed).LastBuildNum; got != 3 {
			t.Fatalf("cursor = %d, want 3", got)
		}
		p3 := covPoll(t, s, eventBuildFailed, job, p2.Cursor)
		if len(p3.Events) != 1 || p3.Events[0].Data["build_number"] != 4 {
			t.Fatalf("build 4 failure not emitted after it finished: %+v", p3.Events)
		}
	})

	t.Run("single build completed", func(t *testing.T) {
		single := map[string]any{"build": "pipelines/a/7"}
		fail := NewServer("", covRunner("", "down", 2))
		covPollErr(t, fail, eventBuildCompleted, single, "")
		bad := NewServer("", covRunner("nope", "", 0))
		covPollErr(t, bad, eventBuildCompleted, single, "")

		s := NewServer("", covSeq(
			`{"number":7,"url":"http://j/7","building":true,"result":"","duration":0}`,
			`{"number":7,"url":"http://j/7","building":false,"result":"SUCCESS","duration":420}`,
			`{"number":7,"url":"http://j/7","building":false,"result":"SUCCESS","duration":420}`,
		))
		p1 := covPoll(t, s, eventBuildCompleted, single, "")
		p2 := covPoll(t, s, eventBuildCompleted, single, p1.Cursor)
		if len(p2.Events) != 1 || p2.Events[0].Data["duration_ms"] != int64(420) {
			t.Fatalf("completion event = %+v", p2.Events)
		}
		p3 := covPoll(t, s, eventBuildCompleted, single, p2.Cursor)
		if len(p3.Events) != 0 {
			t.Fatalf("already-completed build should not re-emit")
		}

		fromEmpty := NewServer("", covSeq(
			`{"number":8,"building":false,"result":""}`,
			`{"number":8,"building":false,"result":"FAILURE","duration":5}`,
		))
		q1 := covPoll(t, fromEmpty, eventBuildCompleted, map[string]any{"build": "pipelines/a/8"}, "")
		q2 := covPoll(t, fromEmpty, eventBuildCompleted, map[string]any{"build": "pipelines/a/8"}, q1.Cursor)
		if len(q2.Events) != 1 {
			t.Fatalf("result after empty result should emit")
		}
	})
}

func TestCovStageEvents(t *testing.T) {
	build := map[string]any{"build": "pipelines/a/1"}
	if err := covPollErr(t, NewServer("", covRunner("", "", 0)), eventStageUpdated, map[string]any{}, ""); err == nil {
		t.Fatalf("missing build should error")
	}
	covPollErr(t, NewServer("", covRunner("", "down", 2)), eventStageUpdated, build, "")
	covPollErr(t, NewServer("", covRunner("nope", "", 0)), eventStageUpdated, build, "")

	s := NewServer("", covSeq(
		`{"stages":[{"id":"1","name":"Build","status":"RUNNING","durationMillis":5},{"id":"2","name":"Test","status":"NOT_EXECUTED"}]}`,
		`{"stages":[{"id":"1","name":"Build","status":"SUCCESS","durationMillis":9},{"id":"2","name":"Test","status":"NOT_EXECUTED"},{"id":"3","name":"Deploy","status":"NOT_EXECUTED"}]}`,
	))
	p1 := covPoll(t, s, eventStageUpdated, build, "")
	if len(p1.Events) != 0 {
		t.Fatalf("baseline should emit nothing")
	}
	p2 := covPoll(t, s, eventStageUpdated, build, p1.Cursor)
	if len(p2.Events) != 2 {
		t.Fatalf("want 2 stage events, got %+v", p2.Events)
	}
	if p2.Events[0].Data["previous_status"] != "RUNNING" || p2.Events[1].Data["previous_status"] != "" {
		t.Fatalf("previous_status wrong: %+v", p2.Events)
	}
}

func TestCovInputEvents(t *testing.T) {
	build := map[string]any{"build": "pipelines/a/1"}
	if err := covPollErr(t, NewServer("", covRunner("", "", 0)), eventInputRequired, map[string]any{}, ""); err == nil {
		t.Fatalf("missing build should error")
	}
	covPollErr(t, NewServer("", covRunner("", "down", 2)), eventInputRequired, build, "")
	covPollErr(t, NewServer("", covRunner("nope", "", 0)), eventInputRequired, build, "")

	s := NewServer("", covSeq(
		`[{"id":"a","message":"ok?","proceedUrl":"p","abortUrl":"x"}]`,
		`[{"id":"a","message":"ok?","proceedUrl":"p","abortUrl":"x"},{"id":"b","message":"second"}]`,
		`[{"id":"a","message":"ok?"},{"id":"b","message":"second"}]`,
	))
	p1 := covPoll(t, s, eventInputRequired, build, "")
	if len(p1.Events) != 0 {
		t.Fatalf("baseline should emit nothing")
	}
	p2 := covPoll(t, s, eventInputRequired, build, p1.Cursor)
	if len(p2.Events) != 1 || p2.Events[0].Data["input_id"] != "b" {
		t.Fatalf("new input not emitted: %+v", p2.Events)
	}
	p3 := covPoll(t, s, eventInputRequired, build, p2.Cursor)
	if len(p3.Events) != 0 {
		t.Fatalf("seen inputs must not re-emit")
	}

	var many []string
	for i := 0; i < maxSeenIDs+1; i++ {
		many = append(many, fmt.Sprintf(`{"id":"i%d","message":"m"}`, i))
	}
	big := NewServer("", covRunner("["+strings.Join(many, ",")+"]", "", 0))
	bp := covPoll(t, big, eventInputRequired, build, "")
	if n := len(covCursor(t, bp.Cursor, eventInputRequired).SeenInputs); n != maxSeenIDs {
		t.Fatalf("seen inputs = %d, want %d", n, maxSeenIDs)
	}
}

func TestCovQueueEvents(t *testing.T) {
	covPollErr(t, NewServer("", covRunner("", "down", 2)), eventQueueUpdated, nil, "")
	covPollErr(t, NewServer("", covRunner("nope", "", 0)), eventQueueUpdated, nil, "")

	s := NewServer("", covSeq(
		`[{"id":1,"task":{"name":"a"},"why":"w","blocked":true,"stuck":false}]`,
		`[{"id":1,"task":{"name":"a"}},{"id":2,"task":{"name":"b"},"why":"x"}]`,
	))
	p1 := covPoll(t, s, eventQueueUpdated, nil, "")
	if len(p1.Events) != 0 {
		t.Fatalf("baseline should emit nothing")
	}
	p2 := covPoll(t, s, eventQueueUpdated, nil, p1.Cursor)
	if len(p2.Events) != 1 || p2.Events[0].Data["queue_id"] != 2 {
		t.Fatalf("new queue item not emitted: %+v", p2.Events)
	}

	var many []string
	for i := 0; i < maxSeenIDs+1; i++ {
		many = append(many, fmt.Sprintf(`{"id":%d,"task":{"name":"t"}}`, i))
	}
	big := NewServer("", covRunner("["+strings.Join(many, ",")+"]", "", 0))
	bp := covPoll(t, big, eventQueueUpdated, nil, "")
	if n := len(covCursor(t, bp.Cursor, eventQueueUpdated).SeenInputs); n != maxSeenIDs {
		t.Fatalf("seen queue ids = %d, want %d", n, maxSeenIDs)
	}
}
