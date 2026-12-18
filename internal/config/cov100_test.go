package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeTempFile struct {
	name     string
	writeErr error
	chmodErr error
	closeErr error
}

func (f *fakeTempFile) Name() string { return f.name }
func (f *fakeTempFile) Write(b []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	return len(b), nil
}
func (f *fakeTempFile) Chmod(os.FileMode) error { return f.chmodErr }
func (f *fakeTempFile) Close() error            { return f.closeErr }

func TestCov100_RedactAndReadDirError(t *testing.T) {
	home := scrubConfigEnv(t)

	err := ValidateBaseURL("ftp://user:secret@example.com")
	if err == nil || !strings.Contains(err.Error(), "(url with credentials)") {
		t.Fatalf("expected redacted error, got %v", err)
	}

	cfgPath := filepath.Join(home, ".config", "jk", "config.json")
	if err := os.MkdirAll(cfgPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(nil); err == nil || !strings.Contains(err.Error(), "Failed to read config file") {
		t.Fatalf("expected Read error on directory, got %v", err)
	}
	if _, err := readRawFile(nil); err == nil || !strings.Contains(err.Error(), "Failed to read config file") {
		t.Fatalf("expected readRawFile error on directory, got %v", err)
	}
}

func TestCov100_WriteErrors(t *testing.T) {
	valid := New("https://jenkins.example.com", "alice", "tok")

	t.Run("mkdir_fails", func(t *testing.T) {
		home := scrubConfigEnv(t)
		if err := os.WriteFile(filepath.Join(home, ".config"), []byte("file"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Write(valid); err == nil || !strings.Contains(err.Error(), "Failed to create config directory") {
			t.Fatalf("expected mkdir error, got %v", err)
		}
	})

	t.Run("marshal_fails", func(t *testing.T) {
		scrubConfigEnv(t)
		orig := jsonMarshalIndent
		t.Cleanup(func() { jsonMarshalIndent = orig })
		jsonMarshalIndent = func(any, string, string) ([]byte, error) {
			return nil, errors.New("marshal boom")
		}
		if err := Write(valid); err == nil || !strings.Contains(err.Error(), "Failed to encode config") {
			t.Fatalf("expected encode error, got %v", err)
		}
	})

	t.Run("createtemp_fails", func(t *testing.T) {
		home := scrubConfigEnv(t)
		dir := filepath.Join(home, ".config", "jk")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		if err := Write(valid); err == nil || !strings.Contains(err.Error(), "Failed to write config file") {
			t.Fatalf("expected CreateTemp error, got %v", err)
		}
	})

	t.Run("write_chmod_close_hooks", func(t *testing.T) {
		scrubConfigEnv(t)
		orig := createTempFile
		t.Cleanup(func() { createTempFile = orig })

		for _, tc := range []struct {
			name string
			fake *fakeTempFile
		}{
			{"write_err", &fakeTempFile{name: "x", writeErr: errors.New("write boom")}},
			{"chmod_err", &fakeTempFile{name: "x", chmodErr: errors.New("chmod boom")}},
			{"close_err", &fakeTempFile{name: "x", closeErr: errors.New("close boom")}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				createTempFile = func(string, string) (configTempFile, error) {
					return tc.fake, nil
				}
				if err := Write(valid); err == nil || !strings.Contains(err.Error(), "Failed to write config file") {
					t.Fatalf("expected %s, got %v", tc.name, err)
				}
			})
		}
	})

	t.Run("rename_fails", func(t *testing.T) {
		home := scrubConfigEnv(t)
		cfgPath := filepath.Join(home, ".config", "jk", "config.json")
		if err := os.MkdirAll(filepath.Join(cfgPath, "nested"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := Write(valid); err == nil || !strings.Contains(err.Error(), "Failed to write config file") {
			t.Fatalf("expected Rename error, got %v", err)
		}
	})
}

func TestCov100_Profiles(t *testing.T) {
	writeRaw := func(t *testing.T, c *Config) {
		t.Helper()
		dir := Dir(nil)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		data, err := json.MarshalIndent(c, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(Path(nil), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("named_profile_invalid", func(t *testing.T) {
		scrubConfigEnv(t)
		writeRaw(t, &Config{
			Profiles: map[string]ProfileConfig{
				"bad": {JenkinsURLValue: "https://a.example.com", Auth: Auth{Type: "bogus"}},
			},
		})
		if _, err := ReadProfile(nil, "bad"); err == nil {
			t.Fatal("expected validation error for named profile")
		}
	})

	t.Run("default_profile_invalid", func(t *testing.T) {
		scrubConfigEnv(t)
		writeRaw(t, &Config{
			DefaultProfile: "bad",
			Profiles: map[string]ProfileConfig{
				"bad": {JenkinsURLValue: "https://a.example.com", Auth: Auth{Type: "bogus"}},
			},
		})
		if _, err := ReadProfile(nil, ""); err == nil {
			t.Fatal("expected validation error for defaultProfile")
		}
	})

	t.Run("single_profile_invalid", func(t *testing.T) {
		scrubConfigEnv(t)
		writeRaw(t, &Config{
			Profiles: map[string]ProfileConfig{
				"only": {JenkinsURLValue: "https://a.example.com", Auth: Auth{Type: "bogus"}},
			},
		})
		if _, err := ReadProfile(nil, ""); err == nil {
			t.Fatal("expected validation error for single profile")
		}
	})

	t.Run("flat_fallback_invalid", func(t *testing.T) {
		scrubConfigEnv(t)
		writeRaw(t, &Config{
			Profiles: map[string]ProfileConfig{
				"a": {JenkinsURLValue: "https://a.example.com", Auth: Auth{Type: "direct", Username: "u", APIToken: "t"}},
				"b": {JenkinsURLValue: "https://b.example.com", Auth: Auth{Type: "direct", Username: "u", APIToken: "t"}},
			},
		})
		if _, err := ReadProfile(nil, ""); err == nil {
			t.Fatal("expected validation error for flat fallback")
		}
	})

	t.Run("use_profile_mirrors_when_flat_empty", func(t *testing.T) {
		scrubConfigEnv(t)
		writeRaw(t, &Config{
			DefaultProfile: "a",
			Profiles: map[string]ProfileConfig{
				"a": {JenkinsURLValue: "https://a.example.com", Auth: Auth{Type: "direct", Username: "u1", APIToken: "t1"}},
				"b": {JenkinsURLValue: "https://b.example.com", Auth: Auth{Type: "direct", Username: "u2", APIToken: "t2"}},
			},
		})
		if err := UseProfile("b"); err != nil {
			t.Fatalf("UseProfile: %v", err)
		}
		got, err := readRawFile(nil)
		if err != nil {
			t.Fatal(err)
		}
		if got.DefaultProfile != "b" || got.JenkinsURLValue != "https://b.example.com" || got.Auth.Username != "u2" {
			t.Fatalf("expected mirrored flat fields, got %+v", got)
		}
	})
}
