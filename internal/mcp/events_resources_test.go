package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestEventsPollAllSixTypesAndTruncation(t *testing.T) {
	t.Run("jenkins.build.started_and_maxEvents_truncation", func(t *testing.T) {
		call := 0
		srv := NewServer("1.0.0", func(_ context.Context, args []string, _, _ string) (string, string, int) {
			call++
			if call == 1 {
				return `[{"id":"10","state":"FINISHED","result":"SUCCESS","durationInMillis":100,"url":"http://j/10"}]`, "", 0
			}
			return `[
				{"id":"10","state":"FINISHED","result":"SUCCESS","durationInMillis":100,"url":"http://j/10"},
				{"id":"11","state":"RUNNING","result":null,"durationInMillis":0,"url":"http://j/11"},
				{"id":"12","state":"RUNNING","result":null,"durationInMillis":0,"url":"http://j/12"}
			]`, "", 0
		})

		msgs1 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"jenkins.build.started","input":{"job":"pipelines/a"}}}`)
		res1 := msgs1[0]["result"].(map[string]any)
		if len(res1["events"].([]any)) != 0 {
			t.Fatalf("baseline poll should emit 0 events, got %v", res1["events"])
		}
		cursor := res1["cursor"].(string)

		msgs2 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":2,"method":"events/poll","params":{"name":"jenkins.build.started","input":{"job":"pipelines/a"},"cursor":"`+cursor+`","maxEvents":1}}`)
		res2 := msgs2[0]["result"].(map[string]any)
		if res2["truncated"] != true {
			t.Fatalf("expected truncated=true, got %v", res2["truncated"])
		}
		evs := res2["events"].([]any)
		if len(evs) != 1 {
			t.Fatalf("expected 1 event after maxEvents=1, got %d", len(evs))
		}
		if evs[0].(map[string]any)["name"] != "jenkins.build.started" {
			t.Fatalf("unexpected event name: %v", evs[0])
		}
	})

	t.Run("jenkins.build.failed", func(t *testing.T) {
		call := 0
		srv := NewServer("1.0.0", func(_ context.Context, _ []string, _, _ string) (string, string, int) {
			call++
			if call == 1 {
				return `[{"id":"5","state":"FINISHED","result":"SUCCESS","durationInMillis":50,"url":"http://j/5"}]`, "", 0
			}
			return `[
				{"id":"5","state":"FINISHED","result":"SUCCESS","durationInMillis":50,"url":"http://j/5"},
				{"id":"6","state":"FINISHED","result":"FAILURE","durationInMillis":120,"url":"http://j/6"}
			]`, "", 0
		})
		msgs1 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"jenkins.build.failed","input":{"job":"pipelines/a"}}}`)
		cursor := msgs1[0]["result"].(map[string]any)["cursor"].(string)
		msgs2 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":2,"method":"events/poll","params":{"name":"jenkins.build.failed","input":{"job":"pipelines/a"},"cursor":"`+cursor+`"}}`)
		evs := msgs2[0]["result"].(map[string]any)["events"].([]any)
		if len(evs) != 1 || evs[0].(map[string]any)["name"] != "jenkins.build.failed" {
			t.Fatalf("expected 1 jenkins.build.failed event, got %v", evs)
		}
	})

	t.Run("jenkins.build.completed_for_job", func(t *testing.T) {
		call := 0
		srv := NewServer("1.0.0", func(_ context.Context, _ []string, _, _ string) (string, string, int) {
			call++
			if call == 1 {
				return `[{"id":"1","state":"FINISHED","result":"SUCCESS","durationInMillis":50,"url":"http://j/1"}]`, "", 0
			}
			return `[
				{"id":"1","state":"FINISHED","result":"SUCCESS","durationInMillis":50,"url":"http://j/1"},
				{"id":"2","state":"FINISHED","result":"UNSTABLE","durationInMillis":80,"url":"http://j/2"}
			]`, "", 0
		})
		msgs1 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"jenkins.build.completed","input":{"job":"pipelines/a"}}}`)
		cursor := msgs1[0]["result"].(map[string]any)["cursor"].(string)
		msgs2 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":2,"method":"events/poll","params":{"name":"jenkins.build.completed","input":{"job":"pipelines/a"},"cursor":"`+cursor+`"}}`)
		evs := msgs2[0]["result"].(map[string]any)["events"].([]any)
		if len(evs) != 1 || evs[0].(map[string]any)["name"] != "jenkins.build.completed" {
			t.Fatalf("expected 1 jenkins.build.completed event, got %v", evs)
		}
	})

	t.Run("jenkins.build.completed_for_build", func(t *testing.T) {
		call := 0
		srv := NewServer("1.0.0", func(_ context.Context, _ []string, _, _ string) (string, string, int) {
			call++
			if call == 1 {
				return `{"number":7,"url":"http://j/7","building":true,"result":"","duration":0}`, "", 0
			}
			return `{"number":7,"url":"http://j/7","building":false,"result":"SUCCESS","duration":420}`, "", 0
		})
		msgs1 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"jenkins.build.completed","input":{"build":"pipelines/a/7"}}}`)
		cursor := msgs1[0]["result"].(map[string]any)["cursor"].(string)
		msgs2 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":2,"method":"events/poll","params":{"name":"jenkins.build.completed","input":{"build":"pipelines/a/7"},"cursor":"`+cursor+`"}}`)
		evs := msgs2[0]["result"].(map[string]any)["events"].([]any)
		if len(evs) != 1 || evs[0].(map[string]any)["name"] != "jenkins.build.completed" {
			t.Fatalf("expected 1 single-build completed event, got %v", evs)
		}
	})

	t.Run("jenkins.build.stage_updated", func(t *testing.T) {
		call := 0
		srv := NewServer("1.0.0", func(_ context.Context, _ []string, _, _ string) (string, string, int) {
			call++
			if call == 1 {
				return `{"stages":[{"id":"1","name":"Build","status":"IN_PROGRESS","durationMillis":10}]}`, "", 0
			}
			return `{"stages":[{"id":"1","name":"Build","status":"SUCCESS","durationMillis":90}]}`, "", 0
		})
		msgs1 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"jenkins.build.stage_updated","input":{"build":"pipelines/a/1"}}}`)
		cursor := msgs1[0]["result"].(map[string]any)["cursor"].(string)
		msgs2 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":2,"method":"events/poll","params":{"name":"jenkins.build.stage_updated","input":{"build":"pipelines/a/1"},"cursor":"`+cursor+`"}}`)
		evs := msgs2[0]["result"].(map[string]any)["events"].([]any)
		if len(evs) != 1 || evs[0].(map[string]any)["name"] != "jenkins.build.stage_updated" {
			t.Fatalf("expected 1 stage_updated event, got %v", evs)
		}
	})

	t.Run("jenkins.input.required", func(t *testing.T) {
		call := 0
		srv := NewServer("1.0.0", func(_ context.Context, _ []string, _, _ string) (string, string, int) {
			call++
			if call == 1 {
				return `[]`, "", 0
			}
			return `[{"id":"approve-1","message":"Deploy?","proceedUrl":"/p","abortUrl":"/a"}]`, "", 0
		})
		msgs1 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"jenkins.input.required","input":{"build":"pipelines/a/1"}}}`)
		cursor := msgs1[0]["result"].(map[string]any)["cursor"].(string)
		msgs2 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":2,"method":"events/poll","params":{"name":"jenkins.input.required","input":{"build":"pipelines/a/1"},"cursor":"`+cursor+`"}}`)
		evs := msgs2[0]["result"].(map[string]any)["events"].([]any)
		if len(evs) != 1 || evs[0].(map[string]any)["name"] != "jenkins.input.required" {
			t.Fatalf("expected 1 input.required event, got %v", evs)
		}
	})

	t.Run("jenkins.queue.updated", func(t *testing.T) {
		call := 0
		srv := NewServer("1.0.0", func(_ context.Context, _ []string, _, _ string) (string, string, int) {
			call++
			if call == 1 {
				return `[]`, "", 0
			}
			return `[{"id":42,"blocked":false,"stuck":false,"why":"Waiting for executor","task":{"name":"my-job"}}]`, "", 0
		})
		msgs1 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"jenkins.queue.updated","input":{}}}`)
		cursor := msgs1[0]["result"].(map[string]any)["cursor"].(string)
		msgs2 := sendRPC(t, srv, `{"jsonrpc":"2.0","id":2,"method":"events/poll","params":{"name":"jenkins.queue.updated","input":{},"cursor":"`+cursor+`"}}`)
		evs := msgs2[0]["result"].(map[string]any)["events"].([]any)
		if len(evs) != 1 || evs[0].(map[string]any)["name"] != "jenkins.queue.updated" {
			t.Fatalf("expected 1 queue.updated event, got %v", evs)
		}
	})
}

func TestEventsInvalidCursorAndStreamNotifications(t *testing.T) {
	srv := NewServer("1.0.0", func(_ context.Context, _ []string, _, _ string) (string, string, int) {
		return `[]`, "", 0
	})

	wrongTypeCursor := base64.StdEncoding.EncodeToString([]byte(`{"type":"jenkins.queue.updated"}`))
	msgs := sendRPC(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"events/poll","params":{"name":"jenkins.queue.updated","cursor":"not-valid-base64!!!"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"events/poll","params":{"name":"jenkins.build.started","input":{"job":"p"},"cursor":"`+wrongTypeCursor+`"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"events/poll","params":{"name":"jenkins.unknown"}}`,
	)
	for _, m := range msgs {
		if m["error"] == nil {
			t.Fatalf("expected error for invalid cursor/event, got %v", m)
		}
	}

	// Test events/stream push notifications (notifications/events/event).
	var mu sync.Mutex
	call := 0
	streamSrv := NewServer("1.0.0", func(_ context.Context, _ []string, _, _ string) (string, string, int) {
		mu.Lock()
		defer mu.Unlock()
		call++
		if call == 1 {
			return `[]`, "", 0
		}
		return `[{"id":99,"blocked":false,"stuck":false,"why":"Queued","task":{"name":"job-x"}}]`, "", 0
	}, WithPollInterval(15*time.Millisecond))

	pr, pw := io.Pipe()
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- streamSrv.Serve(ctx, pr, &out)
	}()

	_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"method":"events/stream","params":{"name":"jenkins.queue.updated","input":{},"maxEvents":1,"timeoutMs":2000}}`+"\n")
	time.Sleep(120 * time.Millisecond)
	_ = pw.Close()
	cancel()
	<-done

	if !strings.Contains(out.String(), `"notifications/events/event"`) {
		t.Fatalf("expected notifications/events/event in stream output, got:\n%s", out.String())
	}
}

func TestResourcesReadSubscribeAndTemplates(t *testing.T) {
	var mu sync.Mutex
	var calls [][]string
	srv := NewServer("1.0.0", func(_ context.Context, args []string, _, _ string) (string, string, int) {
		mu.Lock()
		calls = append(calls, args)
		mu.Unlock()
		return `{"ok":true}`, "", 0
	})

	staticURIs := []string{
		"jenkins://server",
		"jenkins://jobs",
		"jenkins://queue",
		"jenkins://agents",
		"jenkins://views",
		"jenkins://users",
		"jenkins://load",
		"jenkins://credentials",
		"jenkins://profiles",
		"jenkins://schema/types.d.ts",
		"jenkins://schema/tools.json",
	}
	templateURIs := []string{
		"jenkins://builds/my-folder/my-job/42",
		"jenkins://builds/my-folder/my-job/42/failures",
		"jenkins://builds/my-folder/my-job/42/tests",
		"jenkins://builds/my-folder/my-job/42/stages",
	}

	var reqs []string
	id := 1
	for _, uri := range append(staticURIs, templateURIs...) {
		reqs = append(reqs, `{"jsonrpc":"2.0","id":`+jsonInt(id)+`,"method":"resources/read","params":{"uri":"`+uri+`"}}`)
		id++
	}
	reqs = append(reqs,
		`{"jsonrpc":"2.0","id":`+jsonInt(id)+`,"method":"resources/subscribe","params":{"uri":"jenkins://queue"}}`,
		`{"jsonrpc":"2.0","id":`+jsonInt(id+1)+`,"method":"resources/unsubscribe","params":{"uri":"jenkins://queue"}}`,
		`{"jsonrpc":"2.0","id":`+jsonInt(id+2)+`,"method":"resources/read","params":{"uri":"http://invalid"}}`,
		`{"jsonrpc":"2.0","id":`+jsonInt(id+3)+`,"method":"resources/read","params":{"uri":"jenkins://unknown/path"}}`,
	)

	msgs := sendRPC(t, srv, reqs...)
	if len(msgs) != len(reqs) {
		t.Fatalf("got %d responses, want %d", len(msgs), len(reqs))
	}
	byID := map[int]map[string]any{}
	for _, m := range msgs {
		if mid, ok := m["id"].(float64); ok {
			byID[int(mid)] = m
		}
	}
	for i := 1; i <= len(staticURIs)+len(templateURIs); i++ {
		if byID[i]["error"] != nil {
			t.Fatalf("resources/read %d failed: %v", i, byID[i]["error"])
		}
	}
	// Subscribe & unsubscribe succeed.
	if byID[id]["error"] != nil || byID[id+1]["error"] != nil {
		t.Fatalf("subscribe/unsubscribe failed: %v / %v", byID[id], byID[id+1])
	}
	// Invalid URIs return error.
	if byID[id+2]["error"] == nil || byID[id+3]["error"] == nil {
		t.Fatalf("expected errors for invalid resource URIs")
	}
}

func TestPromptsGetAllAndErrors(t *testing.T) {
	srv := NewServer("1.0.0", nil)
	msgs := sendRPC(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":{"name":"diagnose-failure","arguments":{"build":"pipelines/a/1"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"prompts/get","params":{"name":"triage-job","arguments":{"job":"pipelines/a"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"prompts/get","params":{"name":"monitor-build","arguments":{"build":"pipelines/a/1"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"prompts/get","params":{"name":"diagnose-failure","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"prompts/get","params":{"name":"does-not-exist","arguments":{}}}`,
	)
	for i := 0; i < 3; i++ {
		if msgs[i]["error"] != nil {
			t.Fatalf("prompt %d failed: %v", i+1, msgs[i]["error"])
		}
	}
	if msgs[3]["error"] == nil || msgs[4]["error"] == nil {
		t.Fatalf("expected errors for missing arg and unknown prompt")
	}
}

func TestExtraToolsArgumentBuildingAndReadOnly(t *testing.T) {
	var mu sync.Mutex
	var gotArgs [][]string
	srv := NewServer("1.0.0", func(_ context.Context, args []string, _, _ string) (string, string, int) {
		mu.Lock()
		gotArgs = append(gotArgs, args)
		mu.Unlock()
		return `{"ok":true}`, "", 0
	})

	calls := []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"jenkins_stage_log","arguments":{"build":"p/a/1","node_id":"6"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"jenkins_agent","arguments":{"name":"agent-1"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"jenkins_label","arguments":{"label":"linux"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"jenkins_view","arguments":{"name":"All"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"jenkins_users","arguments":{"user_id":"alice"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"jenkins_credentials","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"jenkins_load","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"jenkins_build_action","arguments":{"action":"delete","build":"p/a/1"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"jenkins_job_action","arguments":{"action":"rename","job":"p/a","name":"p/b"}}}`,
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"jenkins_agent_action","arguments":{"action":"toggle-offline","name":"agent-1","message":"maint"}}}`,
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"jenkins_view_action","arguments":{"action":"add-job","view":"All","job":"p/a"}}}`,
		`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"jenkins_system_action","arguments":{"action":"quiet-down","reason":"deploy"}}}`,
		`{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"jenkins_plugin_install","arguments":{"plugin":"git@5.0"}}}`,
	}

	msgs := sendRPC(t, srv, calls...)
	for i, m := range msgs {
		if m["error"] != nil {
			t.Fatalf("call %d returned RPC error: %v", i+1, m["error"])
		}
	}
	if len(gotArgs) != len(calls) {
		t.Fatalf("got %d runner invocations, want %d", len(gotArgs), len(calls))
	}

	// Read-only mode blocks mutating extra tools.
	roSrv := NewServer("1.0.0", nil, WithReadOnly(true))
	roMsgs := sendRPC(t, roSrv,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"jenkins_build_action","arguments":{"action":"delete","build":"p/a/1"}}}`,
	)
	if roMsgs[0]["error"] == nil {
		t.Fatalf("expected error calling mutating tool in read-only mode")
	}
}

func TestCancelledNotificationAndInvalidJSONRPC(t *testing.T) {
	srv := NewServer("1.0.0", nil)
	msgs := sendRPC(t, srv,
		`{not valid json`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`,
		`{"jsonrpc":"2.0","id":99,"method":"unknown/method"}`,
	)
	// Malformed JSON and unknown/method produce 2 error responses; notification produces none.
	if len(msgs) != 2 {
		t.Fatalf("got %d responses, want 2: %v", len(msgs), msgs)
	}
	if msgs[0]["error"] == nil || msgs[1]["error"] == nil {
		t.Fatalf("expected JSON-RPC errors, got %v", msgs)
	}
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
