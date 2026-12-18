package config

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func scrubConfigEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("JENKINS_URL", "")
	t.Setenv("JENKINS_USERNAME", "")
	t.Setenv("JENKINS_API_TOKEN", "")
	t.Setenv("JK_PROFILE", "")
	return home
}

func TestCovValidateProfileNameErrors(t *testing.T) {
	cases := []string{
		"",
		"   ",
		"-starts-with-dash",
		".starts-with-dot",
		"_starts-with-underscore",
		"has space",
		"has/slash",
		strings.Repeat("a", maxProfileNameLength+1),
	}
	for _, name := range cases {
		if err := ValidateProfileName(name); err == nil {
			t.Errorf("ValidateProfileName(%q) = nil, want error", name)
		}
	}
	if err := ValidateProfileName("valid_profile-1.0"); err != nil {
		t.Errorf("ValidateProfileName(valid) = %v, want nil", err)
	}
}

func TestCovReadProfileErrorsAndFallbacks(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		scrubConfigEnv(t)
		if _, err := ReadProfile(nil, ""); err == nil {
			t.Fatal("expected error for missing config file")
		}
	})

	t.Run("corrupt JSON", func(t *testing.T) {
		home := scrubConfigEnv(t)
		p := filepath.Join(home, ".config", "jk", "config.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadProfile(nil, ""); err == nil {
			t.Fatal("expected error for corrupt JSON")
		}
	})

	t.Run("invalid profile name", func(t *testing.T) {
		home := scrubConfigEnv(t)
		p := filepath.Join(home, ".config", "jk", "config.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadProfile(nil, "-bad"); err == nil {
			t.Fatal("expected error for invalid profile name")
		}
	})

	t.Run("missing profile", func(t *testing.T) {
		home := scrubConfigEnv(t)
		p := filepath.Join(home, ".config", "jk", "config.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`{"profiles":{}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadProfile(nil, "nope"); err == nil {
			t.Fatal("expected error for missing profile")
		}
	})

	t.Run("single-profile fallback when top-level auth is empty", func(t *testing.T) {
		home := scrubConfigEnv(t)
		p := filepath.Join(home, ".config", "jk", "config.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		body := `{"profiles":{"only":{"jenkinsUrl":"https://ci.example.com","auth":{"type":"direct","username":"u","apiToken":"t"}}}}`
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := ReadProfile(nil, "")
		if err != nil {
			t.Fatalf("ReadProfile: %v", err)
		}
		if got.JenkinsURLValue != "https://ci.example.com" || got.Auth.Username != "u" {
			t.Fatalf("unexpected resolved config: %+v", got)
		}
	})

	t.Run("world-readable config warning", func(t *testing.T) {
		home := scrubConfigEnv(t)
		p := filepath.Join(home, ".config", "jk", "config.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		body := `{"jenkinsUrl":"https://ci.example.com","auth":{"type":"direct","username":"u","apiToken":"t"}}`
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		var warn bytes.Buffer
		if _, err := ReadProfile(&warn, ""); err != nil {
			t.Fatalf("ReadProfile: %v", err)
		}
		if !strings.Contains(warn.String(), "chmod 600") {
			t.Fatalf("expected world-readable warning, got %q", warn.String())
		}
	})
}

func TestCovWriteUseDeleteProfile(t *testing.T) {
	scrubConfigEnv(t)

	cfg1 := &Config{
		JenkinsURLValue: "https://ci1.example.com/",
		Auth:            Auth{Type: "direct", Username: "u1", APIToken: "t1"},
	}
	cfg2 := &Config{
		JenkinsURLValue: "https://ci2.example.com",
		Auth:            Auth{Type: "direct", Username: "u2", APIToken: "t2"},
	}

	if err := WriteProfile("first", cfg1, false); err != nil {
		t.Fatalf("WriteProfile(first): %v", err)
	}
	if err := WriteProfile("second", cfg2, true); err != nil {
		t.Fatalf("WriteProfile(second): %v", err)
	}

	list, err := ListProfiles(nil)
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	if len(list) != 2 || !list[1].Default || list[1].Name != "second" {
		t.Fatalf("unexpected ListProfiles: %+v", list)
	}

	if err := UseProfile("missing"); err == nil {
		t.Fatal("expected error for UseProfile(missing)")
	}
	if err := UseProfile("first"); err != nil {
		t.Fatalf("UseProfile(first): %v", err)
	}

	if err := DeleteProfile("missing"); err == nil {
		t.Fatal("expected error for DeleteProfile(missing)")
	}
	if err := DeleteProfile("first"); err != nil {
		t.Fatalf("DeleteProfile(first): %v", err)
	}

	list, err = ListProfiles(nil)
	if err != nil {
		t.Fatalf("ListProfiles after delete: %v", err)
	}
	if len(list) != 1 || list[0].Default {
		t.Fatalf("expected defaultProfile cleared after deleting default, got %+v", list)
	}
}

func TestCovProfileEdgeCases(t *testing.T) {
	scrubConfigEnv(t)

	if _, err := ListProfiles(nil); err == nil {
		t.Fatal("expected ListProfiles error when config missing")
	}
	if err := UseProfile("-bad"); err == nil {
		t.Fatal("expected UseProfile error for invalid name")
	}
	if err := UseProfile("valid"); err == nil {
		t.Fatal("expected UseProfile error when config missing")
	}
	if err := DeleteProfile("-bad"); err == nil {
		t.Fatal("expected DeleteProfile error for invalid name")
	}
	if err := DeleteProfile("valid"); err == nil {
		t.Fatal("expected DeleteProfile error when config missing")
	}
	if err := WriteProfile("-bad", &Config{}, false); err == nil {
		t.Fatal("expected WriteProfile error for invalid name")
	}
	if err := WriteProfile("valid", &Config{}, false); err == nil {
		t.Fatal("expected WriteProfile error for invalid config")
	}

	// JK_PROFILE env var fallback
	if err := WriteProfile("envprof", &Config{
		JenkinsURLValue: "https://env.example.com",
		Auth:            Auth{Type: "direct", Username: "u", APIToken: "t"},
	}, false); err != nil {
		t.Fatalf("WriteProfile(envprof): %v", err)
	}
	t.Setenv("JK_PROFILE", "envprof")
	got, err := ReadProfile(nil, "")
	if err != nil {
		t.Fatalf("ReadProfile(JK_PROFILE): %v", err)
	}
	if got.JenkinsURLValue != "https://env.example.com" {
		t.Fatalf("unexpected JK_PROFILE url: %q", got.JenkinsURLValue)
	}
}
