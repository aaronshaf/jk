package mcp

import (
	"context"
	"slices"
	"testing"
)

func toolByName(t *testing.T, name string) toolDef {
	t.Helper()
	for _, td := range registeredTools() {
		if td.Name == name {
			return td
		}
	}
	t.Fatalf("tool %s not found", name)
	return toolDef{}
}

func TestPagedToolsGainLimitAndOffset(t *testing.T) {
	for name := range listTools {
		td := toolByName(t, name)
		for _, k := range []string{"limit", "offset"} {
			if td.InputSchema.Properties[k].Type != "integer" {
				t.Errorf("%s: missing integer %s input", name, k)
			}
		}
	}
	td := toolByName(t, "jenkins_plugins")
	args, _, err := td.BuildArgs(map[string]any{"limit": 5, "offset": 10})
	if err != nil || !slices.Contains(args, "--limit") || !slices.Contains(args, "--offset") {
		t.Fatalf("args = %v err = %v", args, err)
	}
	args, _, _ = td.BuildArgs(map[string]any{})
	if slices.Contains(args, "--limit") || slices.Contains(args, "--offset") {
		t.Fatalf("flags should be omitted when unset: %v", args)
	}
	if _, _, err := toolByName(t, "jenkins_artifacts").BuildArgs(map[string]any{}); err == nil {
		t.Fatal("inner BuildArgs errors must pass through")
	}
}

func TestBuildsToolOffsetAndAll(t *testing.T) {
	td := toolByName(t, "jenkins_builds")
	args, _, err := td.BuildArgs(map[string]any{"job": "pipelines/a", "offset": 5, "all": true})
	if err != nil || !slices.Contains(args, "--offset") || !slices.Contains(args, "--all") {
		t.Fatalf("args = %v err = %v", args, err)
	}
	args, _, _ = td.BuildArgs(map[string]any{"job": "pipelines/a"})
	if slices.Contains(args, "--offset") || slices.Contains(args, "--all") {
		t.Fatalf("unexpected flags: %v", args)
	}
	if _, _, err := td.BuildArgs(map[string]any{}); err == nil {
		t.Fatal("missing job should fail")
	}
}

func TestPageMeta(t *testing.T) {
	if pageMeta("") != nil || pageMeta("Warning: nothing\n") != nil {
		t.Fatal("no hint should give no meta")
	}
	m := pageMeta("More results: showing 1-2 of 9. Next page: --offset 2\n")
	if m["hasMore"] != true || m["nextOffset"] != 2 {
		t.Fatalf("meta = %v", m)
	}
}

func TestToolCallCarriesPageMeta(t *testing.T) {
	srv := NewServer("1.2.3", func(_ context.Context, args []string, _, _ string) (string, string, int) {
		return `[{"id":"a"}]`, "More results: showing 1-1 of 3. Next page: --offset 1\n", 0
	})
	msgs := sendRPC(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"jenkins_users","arguments":{"limit":1}}}`)
	res := msgs[0]["result"].(map[string]any)
	meta, ok := res["_meta"].(map[string]any)
	if !ok || meta["hasMore"] != true || meta["nextOffset"] != float64(1) {
		t.Fatalf("result = %v", res)
	}
}
