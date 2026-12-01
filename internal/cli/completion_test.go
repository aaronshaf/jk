package cli

import (
	"strings"
	"testing"
)

func TestCompletionScriptsAreGenerated(t *testing.T) {
	setupHome(t, nil)
	for shell, marker := range map[string]string{"bash": "bash completion V2 for jk", "zsh": "#compdef jk", "fish": "fish completion for jk", "powershell": "powershell completion for jk"} {
		r := jk(t, "", "completion", shell)
		r.wantCode(t, 0)
		if !strings.Contains(r.stdout, marker) {
			t.Errorf("%s script lacks %q", shell, marker)
		}
	}
	h := jk(t, "", "completion", "bash", "--help")
	h.wantCode(t, 0)
	h.wantOut(t, "jk completion", "source <(jk completion bash)")
	jk(t, "", "help", "completion").wantOut(t, "Setup:")
	jk(t, "", "completion", "nosuch").wantCode(t, 64)
}

func TestShellCompletionSuggestions(t *testing.T) {
	setupHome(t, nil)
	complete := func(args ...string) string {
		return jk(t, "", append([]string{"__complete"}, args...)...).stdout
	}
	if out := complete(""); !strings.Contains(out, "failures") || !strings.Contains(out, "doctor") || !strings.Contains(out, "completion") {
		t.Errorf("command names: %q", out)
	}
	if out := complete("failures", "--s"); !strings.Contains(out, "--shallow") || !strings.Contains(out, "--smart") {
		t.Errorf("flags: %q", out)
	}
	if out := complete("builds", "--format", ""); !strings.Contains(out, "json") || !strings.Contains(out, "xml") || !strings.Contains(out, ":4") {
		t.Errorf("--format values: %q", out)
	}
	if out := complete("help", ""); !strings.Contains(out, "retrigger") || !strings.Contains(out, "doctor") {
		t.Errorf("help topics: %q", out)
	}
	// Locators are not files.
	if out := complete("build", ""); !strings.Contains(out, ":4") {
		t.Errorf("build argument should not complete file names: %q", out)
	}
}
