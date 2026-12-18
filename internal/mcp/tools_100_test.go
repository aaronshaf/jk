package mcp

import (
	"context"
	"sync"
	"testing"
)

func TestExtra100ToolsAndReadOnly(t *testing.T) {
	var mu sync.Mutex
	var got [][]string
	srv := NewServer("1.0.0", func(_ context.Context, args []string, _, _ string) (string, string, int) {
		mu.Lock()
		got = append(got, args)
		mu.Unlock()
		return `{"ok":true}`, "", 0
	})
	msgs := sendRPC(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"jenkins_wfapi_runs","arguments":{"job":"pipelines/app"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"jenkins_changes","arguments":{"build":"pipelines/app/1"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"jenkins_fingerprint","arguments":{"md5":"deadbeef"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"jenkins_create_folder","arguments":{"name":"TeamX","parent":"pipelines/Root"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"jenkins_script","arguments":{"script":"println 1"}}}`,
	)
	for _, m := range msgs {
		if m["error"] != nil {
			t.Fatalf("unexpected RPC error: %v", m)
		}
	}
	if len(got) != 5 {
		t.Fatalf("expected 5 invocations, got %d", len(got))
	}

	ro := NewServer("1.0.0", nil, WithReadOnly(true))
	roMsgs := sendRPC(t, ro,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"jenkins_script","arguments":{"script":"println 1"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"jenkins_create_folder","arguments":{"name":"TeamX"}}}`,
	)
	for _, m := range roMsgs {
		if m["error"] == nil {
			t.Fatalf("expected read-only rejection: %v", m)
		}
	}
}
