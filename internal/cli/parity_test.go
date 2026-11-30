package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/fakejenkins"
)

// TestParityWithTypeScript runs the legacy TypeScript CLI and the Go CLI
// against the same fake Jenkins and requires identical stdout. It is opt-in:
//
//	JK_PARITY=1 go test ./internal/cli -run Parity
//
// It needs bun and the TypeScript sources (src/index.ts) in the repo root.
func TestParityWithTypeScript(t *testing.T) {
	if os.Getenv("JK_PARITY") == "" {
		t.Skip("set JK_PARITY=1 to compare against the TypeScript implementation")
	}
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("bun not installed")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(root, "src", "index.ts")
	if _, err := os.Stat(entry); err != nil {
		t.Skip("TypeScript sources not present")
	}

	srv := newServer(t)
	srv.Runs = nil
	home := os.Getenv("HOME")

	cases := [][]string{
		{"build", projMain10},
		{"build", "-v", projMain10},
		{"build", "--json", projMain10},
		{"build", "--xml", projMain10},
		{"build", "https://j.example.com/job/Proj/job/main/10/"},
		{"build", "pipelines/Proj/green/1"},
		{"builds", "pipelines/Proj/main"},
		{"builds", "pipelines/Proj/main", "-v"},
		{"builds", "pipelines/Proj/main", "--json"},
		{"builds", "pipelines/Proj/main", "--xml"},
		{"builds", "pipelines/Proj/main", "--urls"},
		{"builds", "pipelines/Proj/main", "--format", "xml"},
		{"builds", "pipelines/Proj/empty"},
		{"builds", "pipelines/Proj/empty", "--json"},
		{"builds", "pipelines/Proj/empty", "--xml"},
		{"failures", projMain10},
		{"failures", "--shallow", projMain10},
		{"failures", "--json", projMain10},
		{"failures", "--xml", projMain10},
		{"failures", "--smart", "--xml", projMain10},
		{"failures", "--smart", "--json", projMain10},
		{"failures", "--full", "--json", projMain10},
		{"failures", "--tail", "3", "--xml", projMain10},
		{"failures", "--grep", "error|fatal", "--json", projMain10},
		{"failures", "--grep", "error", "--xml", projMain10},
		{"failures", "pipelines/Proj/green/1"},
		{"failures", "--json", "pipelines/Proj/green/1"},
		{"failures", "--xml", "pipelines/Proj/green/1"},
		{"failures", "https://jenkins.inst-ci.net/job/App%20Fundamentals/job/sentry-inst_jobs/43/", "--xml"},
		{"console", projMain10, "6"},
		{"console", "https://j.example.com/blue/organizations/jenkins/pipelines/Proj/pipelines/sub/detail/sub/3/pipeline/9"},
		{"stop", "https://j.example.com/job/Proj/job/main/10/"},
		{"stop", "--json", "https://j.example.com/job/Proj/job/main/10/"},
		{"stop", "--xml", "https://j.example.com/job/Proj/job/main/10/"},
		{"retrigger", "https://j.example.com/job/Proj/job/main/10/"},
		{"retrigger", "--json", "https://j.example.com/job/Proj/job/main/10/"},
		{"retrigger", "--xml", "--stage", "Unit Tests", "https://j.example.com/job/Proj/job/main/10/"},
		{"schema"},
		{"help"},
		{"help", "build"},
		{"help", "builds"},
		{"help", "failures"},
		{"help", "console"},
		{"help", "stop"},
		{"help", "retrigger"},
		{"help", "schema"},
		{"help", "watch"},
	}
	// Help text changed on purpose in these commands: the stdin examples that
	// never worked and the new exit code table were removed or added.
	helpChanged := map[string]bool{"help": true, "build": true, "failures": true}

	for _, args := range cases {
		name := strings.Join(args, " ")
		t.Run(name, func(t *testing.T) {
			var tsOut bytes.Buffer
			cmd := exec.Command(bun, append([]string{entry}, args...)...)
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME=", "NO_COLOR=1")
			cmd.Stdin = nil
			cmd.Stdout = &tsOut
			_ = cmd.Run()

			goRes := jk(t, "", args...)
			if args[0] == "help" && len(args) == 1 || args[0] == "help" && helpChanged[args[len(args)-1]] {
				t.Skip("help text intentionally changed")
			}
			if goRes.stdout != tsOut.String() {
				t.Errorf("stdout differs\n--- typescript ---\n%s\n--- go ---\n%s", tsOut.String(), goRes.stdout)
			}
		})
	}
	_ = context.Background
	_ = fakejenkins.Username
}
