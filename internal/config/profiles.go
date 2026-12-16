package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
)

const maxProfileNameLength = 64

var profileNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// ProfileSummary describes one named profile without exposing its API token.
type ProfileSummary struct {
	Name       string `json:"name"`
	JenkinsURL string `json:"jenkinsUrl,omitempty"`
	AuthType   string `json:"authType"`
	Username   string `json:"username,omitempty"`
	Default    bool   `json:"default"`
}

// ValidateProfileName checks whether name is a valid profile identifier.
func ValidateProfileName(name string) error {
	if strings.TrimSpace(name) == "" {
		return apperr.New(apperr.KindConfig, "Profile name is required")
	}
	if len(name) > maxProfileNameLength || !profileNamePattern.MatchString(name) {
		return apperr.New(apperr.KindConfig, "Invalid profile name %q: use up to %d letters, digits, '.', '_', or '-', starting with a letter or digit", name, maxProfileNameLength)
	}
	return nil
}

func readRawFile(warn io.Writer) (*Config, error) {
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
	return &c, nil
}

// ReadProfile loads the configuration for the named profile (or JK_PROFILE,
// then defaultProfile, then the flat top-level config).
func ReadProfile(warn io.Writer, profile string) (*Config, error) {
	profile = strings.TrimSpace(profile)
	if profile == "" {
		profile = strings.TrimSpace(os.Getenv("JK_PROFILE"))
	}
	raw, err := readRawFile(warn)
	if err != nil {
		return nil, err
	}
	if profile != "" {
		if err := ValidateProfileName(profile); err != nil {
			return nil, err
		}
		pc, ok := raw.Profiles[profile]
		if !ok {
			return nil, apperr.New(apperr.KindConfig, "Profile %q not found in %s", profile, Path(nil))
		}
		resolved := &Config{
			JenkinsURLValue: pc.JenkinsURLValue,
			Auth:            pc.Auth,
		}
		if err := resolved.Validate(); err != nil {
			return nil, err
		}
		return resolved, nil
	}
	if raw.DefaultProfile != "" {
		if pc, ok := raw.Profiles[raw.DefaultProfile]; ok {
			resolved := &Config{
				JenkinsURLValue: pc.JenkinsURLValue,
				Auth:            pc.Auth,
			}
			if err := resolved.Validate(); err != nil {
				return nil, err
			}
			return resolved, nil
		}
	}
	if raw.Auth.Type == "" && len(raw.Profiles) == 1 {
		for _, pc := range raw.Profiles {
			resolved := &Config{
				JenkinsURLValue: pc.JenkinsURLValue,
				Auth:            pc.Auth,
			}
			if err := resolved.Validate(); err != nil {
				return nil, err
			}
			return resolved, nil
		}
	}
	if err := raw.Validate(); err != nil {
		return nil, err
	}
	return raw, nil
}

// ListProfiles returns summaries of all configured named profiles.
func ListProfiles(warn io.Writer) ([]ProfileSummary, error) {
	raw, err := readRawFile(warn)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(raw.Profiles))
	for name := range raw.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]ProfileSummary, 0, len(names))
	for _, name := range names {
		pc := raw.Profiles[name]
		out = append(out, ProfileSummary{
			Name:       name,
			JenkinsURL: pc.JenkinsURLValue,
			AuthType:   pc.Auth.Type,
			Username:   pc.Auth.Username,
			Default:    name == raw.DefaultProfile,
		})
	}
	return out, nil
}

// WriteProfile saves a named profile into config.json, preserving other profiles.
func WriteProfile(name string, cfg *Config, setDefault bool) error {
	if err := ValidateProfileName(name); err != nil {
		return err
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	raw, err := readRawFile(nil)
	if err != nil {
		raw = &Config{}
	}
	if raw.Profiles == nil {
		raw.Profiles = map[string]ProfileConfig{}
	}
	raw.Profiles[name] = ProfileConfig{
		JenkinsURLValue: strings.TrimSuffix(cfg.JenkinsURLValue, "/"),
		Auth:            cfg.Auth,
	}
	if setDefault || (raw.DefaultProfile == "" && raw.JenkinsURLValue == "") {
		raw.DefaultProfile = name
	}
	// Preserve flat fields if present; otherwise mirror the default profile for backward compat.
	if raw.Auth.Type == "" {
		raw.JenkinsURLValue = raw.Profiles[raw.DefaultProfile].JenkinsURLValue
		raw.Auth = raw.Profiles[raw.DefaultProfile].Auth
	}
	return Write(raw)
}

// UseProfile sets defaultProfile in config.json.
func UseProfile(name string) error {
	if err := ValidateProfileName(name); err != nil {
		return err
	}
	raw, err := readRawFile(nil)
	if err != nil {
		return err
	}
	pc, ok := raw.Profiles[name]
	if !ok {
		return apperr.New(apperr.KindConfig, "Profile %q not found", name)
	}
	raw.DefaultProfile = name
	if raw.Auth.Type == "" {
		raw.JenkinsURLValue = pc.JenkinsURLValue
		raw.Auth = pc.Auth
	}
	return Write(raw)
}

// DeleteProfile removes a named profile from config.json.
func DeleteProfile(name string) error {
	if err := ValidateProfileName(name); err != nil {
		return err
	}
	raw, err := readRawFile(nil)
	if err != nil {
		return err
	}
	if _, ok := raw.Profiles[name]; !ok {
		return apperr.New(apperr.KindConfig, "Profile %q not found", name)
	}
	delete(raw.Profiles, name)
	if raw.DefaultProfile == name {
		raw.DefaultProfile = ""
	}
	return Write(raw)
}
