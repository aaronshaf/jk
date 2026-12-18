package cli

import "testing"

func TestResolveCommand(t *testing.T) {
	if err := ResolveCommand([]string{"builds", "--json", "pipelines/x"}); err != nil {
		t.Fatalf("builds should resolve: %v", err)
	}
	if err := ResolveCommand([]string{"definitely-not-a-command"}); err == nil {
		t.Fatal("unknown command should not resolve")
	}
	if err := ResolveCommand([]string{"builds", "--nope", "x"}); err == nil {
		t.Fatal("unknown flag should not resolve")
	}
	if err := ResolveCommand([]string{"builds", "--limit=3", "--offset", "1", "--json", "x"}); err != nil {
		t.Fatalf("known flags should resolve: %v", err)
	}
	if err := ResolveCommand(nil); err == nil {
		t.Fatal("empty args should not resolve")
	}
}
