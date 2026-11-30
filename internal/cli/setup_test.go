package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
)

func wizHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	return filepath.Join(home, "xdg", "jk", "config.json")
}

func runSetupWith(input string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = Execute(context.Background(), []string{"setup"}, &Env{Stdin: strings.NewReader(input), Stdout: &out, Stderr: &errb})
	return code, out.String(), errb.String()
}

func TestSetupDirectWritesConfig(t *testing.T) {
	path := wizHome(t)
	code, out, errs := runSetupWith("2\ny\nhttps://jenkins.example.com/\nalice\ns3cret-token\n")
	if code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, out, errs)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", st.Mode().Perm())
	}
	data, _ := os.ReadFile(path)
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"jenkinsUrl": "https://jenkins.example.com",
		"auth":       map[string]any{"type": "direct", "username": "alice", "apiToken": "s3cret-token"},
	}
	if gj, _ := json.Marshal(got); string(gj) != mustJSON(want) {
		t.Fatalf("config = %s", data)
	}
	for _, s := range []string{"=== Jenkins CLI Setup ===", "Credentials stored with secure file permissions (600)."} {
		if !strings.Contains(out, s) {
			t.Errorf("stdout missing %q", s)
		}
	}
	if strings.Contains(out, "s3cret-token") || strings.Contains(errs, "s3cret-token") {
		t.Error("token echoed")
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestSetupEnvMode(t *testing.T) {
	path := wizHome(t)
	code, out, _ := runSetupWith("1\n")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	data, _ := os.ReadFile(path)
	if mustJSON(mustDecode(t, data)) != `{"auth":{"type":"env"}}` {
		t.Fatalf("config = %s", data)
	}
	if !strings.Contains(out, "export JENKINS_API_TOKEN='your-api-token'") {
		t.Errorf("stdout = %s", out)
	}
}

func mustDecode(t *testing.T, data []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSetupRetriesInvalidAnswers(t *testing.T) {
	path := wizHome(t)
	input := "x\n2\ny\n\nftp://nope\nhttp://ci.local\n\nbob\n\ntok\n"
	code, _, errs := runSetupWith(input)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	for _, s := range []string{"Invalid choice. Please enter 1 or 2.", "Jenkins URL cannot be empty", "Invalid URL format. Must start with http:// or https://", "Username cannot be empty", "API token cannot be empty"} {
		if !strings.Contains(errs, s) {
			t.Errorf("stderr missing %q:\n%s", s, errs)
		}
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"username": "bob"`) {
		t.Fatalf("config = %s", data)
	}
}

func TestSetupCancel(t *testing.T) {
	path := wizHome(t)
	code, out, _ := runSetupWith("2\nn\n")
	if code != 0 || !strings.Contains(out, "Setup cancelled.") {
		t.Fatalf("exit %d: %s", code, out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("config should not exist")
	}
}

func TestSetupEOFFailsInsteadOfLooping(t *testing.T) {
	wizHome(t)
	code, _, errs := runSetupWith("2\ny\n\n")
	if code != apperr.ExitConfig || !strings.Contains(errs, "Setup failed: input ended") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

func TestSetupWarnsWhenConfigExists(t *testing.T) {
	path := wizHome(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"auth":{"type":"env"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := runSetupWith("2\nn\n")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, s := range []string{"Configuration already exists at: " + path, "Running setup wizard will overwrite the existing configuration."} {
		if !strings.Contains(out, s) {
			t.Errorf("stdout missing %q:\n%s", s, out)
		}
	}
}
