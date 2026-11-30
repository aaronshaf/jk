// Package config reads and writes jk's config file.
package config

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
)

// Auth selects how credentials are obtained.
type Auth struct {
	Type     string `json:"type"`
	Username string `json:"username,omitempty"`
	APIToken string `json:"apiToken,omitempty"`
}

// Config is the on-disk configuration (~/.config/jk/config.json).
type Config struct {
	JenkinsURLValue string `json:"jenkinsUrl,omitempty"`
	Auth            Auth   `json:"auth"`
}

var urlPattern = regexp.MustCompile(`^https?://.+`)

// Validate checks the config against the schema.
func (c *Config) Validate() error {
	if c.JenkinsURLValue != "" && !urlPattern.MatchString(c.JenkinsURLValue) {
		return apperr.New(apperr.KindConfig, "Invalid config format: jenkinsUrl must start with http:// or https://")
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
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, apperr.Wrap(apperr.KindConfig, err, "Failed to parse config file: %v", err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Write saves the config with mode 0600.
func Write(c *Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(os.Stderr), 0o700); err != nil {
		return apperr.Wrap(apperr.KindConfig, err, "Failed to create config directory: %v", err)
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return apperr.Wrap(apperr.KindConfig, err, "Failed to encode config: %v", err)
	}
	p := Path(nil)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return apperr.Wrap(apperr.KindConfig, err, "Failed to write config file: %v", err)
	}
	return os.Chmod(p, 0o600)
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
			return strings.TrimSuffix(u, "/"), nil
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
