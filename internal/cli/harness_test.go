package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/fakejenkins"
)

type result struct {
	stdout, stderr string
	code           int
}

// setupHome points HOME at a temp dir with a config for srv (nil: no config).
func setupHome(t *testing.T, srv *fakejenkins.Server) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("NO_COLOR", "1")
	t.Setenv("JENKINS_URL", "")
	t.Setenv("JENKINS_USERNAME", "")
	t.Setenv("JENKINS_API_TOKEN", "")
	if srv != nil {
		dir := filepath.Join(home, ".config", "jk")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(srv.ConfigJSON()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func jk(t *testing.T, stdin string, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	env := &Env{Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errb}
	code := Execute(context.Background(), args, env)
	return result{out.String(), errb.String(), code}
}

var currentBase string

// base is the URL of the server created by the latest newServer call.
func base() string { return currentBase }

func newServer(t *testing.T) *fakejenkins.Server {
	t.Helper()
	srv := fakejenkins.New()
	currentBase = srv.URL
	t.Cleanup(srv.Close)
	setupHome(t, srv)
	return srv
}

func (r result) wantCode(t *testing.T, code int) {
	t.Helper()
	if r.code != code {
		t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", r.code, code, r.stdout, r.stderr)
	}
}

func (r result) wantOut(t *testing.T, substr ...string) {
	t.Helper()
	for _, s := range substr {
		if !strings.Contains(r.stdout, s) {
			t.Errorf("stdout missing %q:\n%s", s, r.stdout)
		}
	}
}

func (r result) wantErr(t *testing.T, substr ...string) {
	t.Helper()
	for _, s := range substr {
		if !strings.Contains(r.stderr, s) {
			t.Errorf("stderr missing %q:\n%s", s, r.stderr)
		}
	}
}

func (r result) noOut(t *testing.T, substr ...string) {
	t.Helper()
	for _, s := range substr {
		if strings.Contains(r.stdout, s) {
			t.Errorf("stdout should not contain %q:\n%s", s, r.stdout)
		}
	}
}

func writeConfig(t *testing.T, body string) {
	t.Helper()
	home := os.Getenv("HOME")
	dir := filepath.Join(home, ".config", "jk")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fakejenkinsToken() string { return fakejenkins.Token }

// fakeConfig returns the config body of the most recent newServer.
func fakeConfig(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".config", "jk", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
