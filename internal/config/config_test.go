package config

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
)

func isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("JENKINS_URL", "")
	t.Setenv("JENKINS_USERNAME", "")
	t.Setenv("JENKINS_API_TOKEN", "")
	return home
}

func TestDirResolution(t *testing.T) {
	home := isolate(t)
	cases := []struct {
		name, xdg, want string
		warning         bool
	}{
		{"default", "", filepath.Join(home, ".config", "jk"), false},
		{"inside home", filepath.Join(home, "cfg"), filepath.Join(home, "cfg", "jk"), false},
		{"relative", "relative/path", filepath.Join(home, ".config", "jk"), true},
		{"outside home", "/var/tmp/elsewhere", filepath.Join(home, ".config", "jk"), true},
		{"sibling with shared prefix", home + "-evil", filepath.Join(home, ".config", "jk"), true},
		{"system etc", "/etc/xdg", "/etc/xdg/jk", false},
		{"opt config", "/opt/config", "/opt/config/jk", false},
		{"traversal out of home", filepath.Join(home, "..", "other"), filepath.Join(home, ".config", "jk"), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", c.xdg)
			var warn bytes.Buffer
			if got := Dir(&warn); got != c.want {
				t.Errorf("Dir = %q, want %q", got, c.want)
			}
			if (warn.Len() > 0) != c.warning {
				t.Errorf("warning = %q, want warning=%v", warn.String(), c.warning)
			}
		})
	}
}

func TestWriteReadRoundTrip(t *testing.T) {
	isolate(t)
	if Exists() {
		t.Fatal("config should not exist yet")
	}
	c := New("https://jenkins.example.com/", "alice", "tok")
	if err := Write(c); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(Path(nil))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("config mode = %v, want 0600", info.Mode().Perm())
	}
	data, _ := os.ReadFile(Path(nil))
	want := "{\n  \"jenkinsUrl\": \"https://jenkins.example.com\",\n  \"auth\": {\n    \"type\": \"direct\",\n    \"username\": \"alice\",\n    \"apiToken\": \"tok\"\n  }\n}"
	if string(data) != want {
		t.Errorf("file =\n%s\nwant\n%s", data, want)
	}
	got, err := Read(nil)
	if err != nil || got.Auth.Username != "alice" || got.JenkinsURLValue != "https://jenkins.example.com" {
		t.Errorf("Read = %+v, %v", got, err)
	}
	if !Exists() {
		t.Error("Exists should be true")
	}

	// Overwriting tightens permissions of a loose existing file.
	if err := os.Chmod(Path(nil), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(c); err != nil {
		t.Fatal(err)
	}
	info, _ = os.Stat(Path(nil))
	if info.Mode().Perm() != 0o600 {
		t.Errorf("rewrite mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestReadsLegacyTypeScriptConfig(t *testing.T) {
	isolate(t)
	if err := os.MkdirAll(Dir(nil), 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := `{"jenkinsUrl":"https://jenkins.example.com","auth":{"type":"direct","username":"u","apiToken":"t"},"extra":"ignored"}`
	if err := os.WriteFile(Path(nil), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	h, _ := c.AuthHeader()
	if h != "Basic dTp0" {
		t.Errorf("AuthHeader = %q", h)
	}
}

func TestReadErrors(t *testing.T) {
	isolate(t)
	_, err := Read(nil)
	if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindConfig || !strings.Contains(e.Message, "jk setup") {
		t.Errorf("missing config error = %v", err)
	}
	_ = os.MkdirAll(Dir(nil), 0o700)
	bad := map[string]string{
		"not json":        "{",
		"bad url":         `{"jenkinsUrl":"ftp://x","auth":{"type":"env"}}`,
		"no auth":         `{}`,
		"unknown auth":    `{"auth":{"type":"oauth"}}`,
		"direct no token": `{"auth":{"type":"direct","username":"u"}}`,
	}
	for name, body := range bad {
		_ = os.WriteFile(Path(nil), []byte(body), 0o600)
		if _, err := Read(nil); err == nil || apperr.ExitCode(err) != apperr.ExitConfig {
			t.Errorf("%s: err = %v, want config error", name, err)
		}
	}
	if err := Write(&Config{Auth: Auth{Type: "direct"}}); apperr.ExitCode(err) != apperr.ExitConfig {
		t.Errorf("Write invalid config err = %v", err)
	}
}

func TestEnvAuthResolution(t *testing.T) {
	isolate(t)
	c := &Config{JenkinsURLValue: "https://from-file.example.com", Auth: Auth{Type: "env"}}

	if _, err := c.AuthHeader(); err == nil {
		t.Error("env auth without variables should fail")
	}
	t.Setenv("JENKINS_USERNAME", "u")
	t.Setenv("JENKINS_API_TOKEN", "t")
	if h, err := c.AuthHeader(); err != nil || h != "Basic dTp0" {
		t.Errorf("AuthHeader = %q, %v", h, err)
	}

	if u, _ := c.JenkinsURL(); u != "https://from-file.example.com" {
		t.Errorf("fallback URL = %q", u)
	}
	t.Setenv("JENKINS_URL", "https://from-env.example.com/")
	if u, _ := c.JenkinsURL(); u != "https://from-env.example.com" {
		t.Errorf("env URL = %q", u)
	}

	// JENKINS_URL is ignored for direct auth.
	d := New("https://direct.example.com", "u", "t")
	if u, _ := d.JenkinsURL(); u != "https://direct.example.com" {
		t.Errorf("direct URL = %q", u)
	}
	t.Setenv("JENKINS_URL", "")
	if _, err := (&Config{Auth: Auth{Type: "env"}}).JenkinsURL(); err == nil {
		t.Error("missing URL should fail")
	}
}
