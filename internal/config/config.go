// Package config reads and writes jk's config file.
package config

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
)

// Auth selects how credentials are obtained.
type Auth struct {
	Type     string `json:"type"`
	Username string `json:"username,omitempty"`
	APIToken string `json:"apiToken,omitempty"`
}

// ProfileConfig is a named Jenkins server configuration stored in config.json.
type ProfileConfig struct {
	JenkinsURLValue string `json:"jenkinsUrl,omitempty"`
	Auth            Auth   `json:"auth"`
}

// Config is the on-disk configuration (~/.config/jk/config.json).
type Config struct {
	JenkinsURLValue string                   `json:"jenkinsUrl,omitempty"`
	Auth            Auth                     `json:"auth,omitempty"`
	DefaultProfile  string                   `json:"defaultProfile,omitempty"`
	Profiles        map[string]ProfileConfig `json:"profiles,omitempty"`
}

// ValidateBaseURL checks a Jenkins base URL: http or https, a host, and no
// credentials, query or fragment. Credentials in the URL would be echoed in
// every error message.
func ValidateBaseURL(raw string) error {
	u, err := url.Parse(raw)
	switch {
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		return apperr.New(apperr.KindConfig, "Invalid Jenkins URL %q: it must start with http:// or https:// and include a host", redact(raw))
	case u.User != nil:
		return apperr.New(apperr.KindConfig, "Invalid Jenkins URL: remove the credentials from the URL; use the username and API token settings")
	case u.RawQuery != "" || u.Fragment != "":
		return apperr.New(apperr.KindConfig, "Invalid Jenkins URL %q: query strings and fragments are not allowed", raw)
	}
	return nil
}

func redact(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.User != nil {
		return "(url with credentials)"
	}
	return raw
}

// Validate checks the config against the schema.
func (c *Config) Validate() error {
	if c.JenkinsURLValue != "" {
		if err := ValidateBaseURL(c.JenkinsURLValue); err != nil {
			return apperr.New(apperr.KindConfig, "Invalid config format: %s", err.Error())
		}
	}
	switch c.Auth.Type {
	case "direct":
		if c.Auth.Username == "" || c.Auth.APIToken == "" {
			return apperr.New(apperr.KindConfig, "Invalid config format: direct auth needs username and apiToken")
		}
	case "env":
	default:
		return apperr.New(apperr.KindConfig, "Invalid config format: auth.type must be \"direct\" or \"env\"")
	}
	return nil
}

// Dir returns the config directory. warn receives non-fatal warnings and may
// be nil.
func Dir(warn io.Writer) string {
	home, _ := os.UserHomeDir()
	base := filepath.Join(home, ".config")
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		switch {
		case !filepath.IsAbs(x):
			warnf(warn, "Warning: XDG_CONFIG_HOME is not an absolute path, using default ~/.config\n")
		case !safeConfigBase(filepath.Clean(x), home):
			warnf(warn, "Warning: XDG_CONFIG_HOME points outside safe directories, using default ~/.config\n")
		default:
			base = filepath.Clean(x)
		}
	}
	return filepath.Join(base, "jk")
}

func warnf(w io.Writer, format string) {
	if w != nil {
		fmt.Fprint(w, format)
	}
}

func within(path, root string) bool {
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}

func safeConfigBase(resolved, home string) bool {
	if home != "" && within(resolved, filepath.Clean(home)) {
		return true
	}
	return within(resolved, "/etc") || within(resolved, "/usr/local/etc") || resolved == "/opt/config"
}

// Path returns the config file path.
func Path(warn io.Writer) string { return filepath.Join(Dir(warn), "config.json") }

// Exists reports whether a config file exists.
func Exists() bool {
	_, err := os.Stat(Path(nil))
	return err == nil
}

// Read loads and validates the config file.
func Read(warn io.Writer) (*Config, error) {
	p := Path(warn)
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, apperr.New(apperr.KindConfig, "Config file not found at %s. Run 'jk setup' to create it.", p)
		}
		return nil, apperr.Wrap(apperr.KindConfig, err, "Failed to read config file: %v", err)
	}
	if info, err := os.Stat(p); err == nil && runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		warnf(warn, fmt.Sprintf("Warning: %s is readable by other users; run: chmod 600 %s\n", p, p))
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, apperr.Wrap(apperr.KindConfig, err, "Failed to parse config file: %v", err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

type configTempFile interface {
	Name() string
	Write([]byte) (int, error)
	Chmod(os.FileMode) error
	Close() error
}

var (
	jsonMarshalIndent = json.MarshalIndent
	createTempFile    = func(dir, pattern string) (configTempFile, error) {
		return os.CreateTemp(dir, pattern)
	}
)

// Write saves the config with mode 0600.
func Write(c *Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(os.Stderr), 0o700); err != nil {
		return apperr.Wrap(apperr.KindConfig, err, "Failed to create config directory: %v", err)
	}
	data, err := jsonMarshalIndent(c, "", "  ")
	if err != nil {
		return apperr.Wrap(apperr.KindConfig, err, "Failed to encode config: %v", err)
	}
	p := Path(nil)
	// Write a private temp file and rename it so a crash never leaves a
	// truncated config or a briefly world-readable token.
	tmp, err := createTempFile(filepath.Dir(p), ".config-*.json")
	if err != nil {
		return apperr.Wrap(apperr.KindConfig, err, "Failed to write config file: %v", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return apperr.Wrap(apperr.KindConfig, err, "Failed to write config file: %v", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return apperr.Wrap(apperr.KindConfig, err, "Failed to write config file: %v", err)
	}
	if err := tmp.Close(); err != nil {
		return apperr.Wrap(apperr.KindConfig, err, "Failed to write config file: %v", err)
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		return apperr.Wrap(apperr.KindConfig, err, "Failed to write config file: %v", err)
	}
	return nil
}

// New builds a direct-auth config. A trailing slash on url is removed.
func New(url, username, token string) *Config {
	return &Config{
		JenkinsURLValue: strings.TrimSuffix(url, "/"),
		Auth:            Auth{Type: "direct", Username: username, APIToken: token},
	}
}

// JenkinsURL resolves the Jenkins base URL. With env auth, JENKINS_URL wins.
func (c *Config) JenkinsURL() (string, error) {
	if c.Auth.Type == "env" {
		if u := os.Getenv("JENKINS_URL"); u != "" {
			u = strings.TrimRight(u, "/")
			if err := ValidateBaseURL(u); err != nil {
				return "", apperr.New(apperr.KindConfig, "JENKINS_URL: %s", err.Error())
			}
			return u, nil
		}
	}
	if c.JenkinsURLValue != "" {
		return c.JenkinsURLValue, nil
	}
	return "", apperr.New(apperr.KindConfig, "Jenkins URL not configured. Set JENKINS_URL environment variable or run 'jk setup'")
}

// AuthHeader returns the HTTP Basic auth header value.
func (c *Config) AuthHeader() (string, error) {
	user, token := c.Auth.Username, c.Auth.APIToken
	if c.Auth.Type == "env" {
		user, token = os.Getenv("JENKINS_USERNAME"), os.Getenv("JENKINS_API_TOKEN")
		if user == "" || token == "" {
			return "", apperr.New(apperr.KindConfig, "Environment variable auth configured but JENKINS_USERNAME or JENKINS_API_TOKEN not set")
		}
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+token)), nil
}
