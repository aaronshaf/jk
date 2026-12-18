package jenkins

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
)

// Plugins lists installed Jenkins plugins.
func (o *Operations) Plugins(ctx context.Context) ([]PluginInfo, error) {
	const tree = "plugins[shortName,longName,version,active,enabled,hasUpdate]"
	data, err := o.Client.GetJSON(ctx, "/pluginManager/api/json?depth=1&tree="+url.QueryEscape(tree))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Plugins []PluginInfo `json:"plugins"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid plugins response: %v", err)
	}
	if payload.Plugins == nil {
		return []PluginInfo{}, nil
	}
	return payload.Plugins, nil
}

// ServerInfo returns top-level Jenkins controller metadata and version.
func (o *Operations) ServerInfo(ctx context.Context) (*ServerInfo, error) {
	const tree = "mode,nodeDescription,description,numExecutors,quietingDown,useSecurity"
	raw, err := o.Client.DoRaw(ctx, http.MethodGet, "/api/json?tree="+url.QueryEscape(tree), "", nil, "application/json")
	if err != nil {
		return nil, err
	}
	if raw.Status == http.StatusUnauthorized || raw.Status == http.StatusForbidden {
		return nil, &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication failed", StatusCode: raw.Status}
	}
	if raw.Status < 200 || raw.Status >= 300 {
		return nil, &apperr.Error{Kind: apperr.KindNetwork, Message: fmt.Sprintf("HTTP %d: %s", raw.Status, http.StatusText(raw.Status)), StatusCode: raw.Status}
	}
	var info ServerInfo
	if err := json.Unmarshal(raw.Body, &info); err != nil {
		return nil, validationError("invalid server info response: %v", err)
	}
	info.Version = raw.Headers.Get("X-Jenkins")
	return &info, nil
}

// RawAPI executes an arbitrary authenticated request against Jenkins.
func (o *Operations) RawAPI(ctx context.Context, method, apiPath, contentType string, body []byte) (*RawResponse, error) {
	return o.Client.DoRaw(ctx, method, apiPath, contentType, body, "application/json, text/plain;q=0.9, */*;q=0.8")
}

// UserInfo describes a Jenkins user (/me/api/json or /user/{id}/api/json).
type UserInfo struct {
	ID          string `json:"id"`
	FullName    string `json:"fullName"`
	AbsoluteURL string `json:"absoluteUrl,omitempty"`
	Description string `json:"description,omitempty"`
}

// LoadStat is one metric bucket from /overallLoad/api/json.
type LoadStat struct {
	Min  float64 `json:"min,omitempty"`
	Hour float64 `json:"hour,omitempty"`
	Sec  float64 `json:"sec10,omitempty"`
}

// OverallLoad represents Jenkins controller executor/queue load statistics.
type OverallLoad struct {
	BusyExecutors      map[string]any `json:"busyExecutors,omitempty"`
	TotalExecutors     map[string]any `json:"totalExecutors,omitempty"`
	AvailableExecutors map[string]any `json:"availableExecutors,omitempty"`
	QueueLength        map[string]any `json:"queueLength,omitempty"`
}

// CredentialSummary describes a credential entry without ever exposing secrets.
type CredentialSummary struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName,omitempty"`
	Description string `json:"description,omitempty"`
	TypeName    string `json:"typeName,omitempty"`
}

func (c *Client) postWithBody(ctx context.Context, path, contentType string, body []byte) (*RawResponse, error) {
	raw, err := c.DoRaw(ctx, http.MethodPost, path, contentType, body, "application/json, text/plain;q=0.9, */*;q=0.8")
	if err != nil {
		return nil, err
	}
	fullURL := c.baseURL + path
	if !strings.HasPrefix(path, "/") {
		fullURL = c.baseURL + "/" + path
	}
	if raw.Status >= 300 && raw.Status < 400 {
		loc := schemeHost.ReplaceAllString(raw.Location, "")
		if loginRedirect.MatchString(loc) {
			return nil, &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication failed: redirected to login page.", URL: fullURL, StatusCode: raw.Status}
		}
		if raw.Status != http.StatusFound && raw.Status != http.StatusSeeOther {
			return nil, &apperr.Error{Kind: apperr.KindNetwork, Message: fmt.Sprintf("Jenkins redirected (HTTP %d) to %s", raw.Status, raw.Location), URL: fullURL, StatusCode: raw.Status}
		}
		return raw, nil
	}
	if raw.Status == http.StatusUnauthorized {
		return nil, &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication failed. Check your username and API token.", URL: fullURL, StatusCode: 401}
	}
	if raw.Status == http.StatusForbidden {
		return nil, &apperr.Error{Kind: apperr.KindAuth, Message: "Permission denied. Your API token may not have write access.", URL: fullURL, StatusCode: 403}
	}
	if raw.Status < 200 || raw.Status >= 300 {
		msg := fmt.Sprintf("HTTP %d: %s", raw.Status, http.StatusText(raw.Status))
		if detail := strings.TrimSpace(string(raw.Body)); detail != "" && len(detail) < 300 {
			msg += " (" + detail + ")"
		}
		return nil, &apperr.Error{Kind: apperr.KindNetwork, Message: msg, URL: fullURL, StatusCode: raw.Status}
	}
	return raw, nil
}

// CurrentUser fetches /me/api/json.
func (o *Operations) CurrentUser(ctx context.Context) (*UserInfo, error) {
	data, err := o.Client.GetJSON(ctx, "/me/api/json?tree="+url.QueryEscape("id,fullName,absoluteUrl,description"))
	if err != nil {
		return nil, err
	}
	var u UserInfo
	if err := json.Unmarshal(data, &u); err != nil {
		return nil, validationError("invalid current user response: %v", err)
	}
	return &u, nil
}

// UserDetail fetches /user/{id}/api/json.
func (o *Operations) UserDetail(ctx context.Context, id string) (*UserInfo, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, apperr.New(apperr.KindUsage, "User ID is required")
	}
	data, err := o.Client.GetJSON(ctx, "/user/"+encodeSegment(id)+"/api/json?tree="+url.QueryEscape("id,fullName,absoluteUrl,description"))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "User not found: %s", id)
		}
		return nil, err
	}
	var u UserInfo
	if err := json.Unmarshal(data, &u); err != nil {
		return nil, validationError("invalid user detail response: %v", err)
	}
	return &u, nil
}

// People lists known Jenkins users via /asynchPeople/api/json (falling back to
// /people/api/json or /me/api/json on newer Jenkins where asynchPeople is disabled).
func (o *Operations) People(ctx context.Context) ([]UserInfo, error) {
	const tree = "users[user[id,fullName,absoluteUrl,description]]"
	var data []byte
	var err error
	for _, ep := range []string{"/asynchPeople/api/json?tree=", "/people/api/json?tree="} {
		data, err = o.Client.GetJSON(ctx, ep+url.QueryEscape(tree))
		if err == nil {
			break
		}
		if !isStatus(err, 404) {
			return nil, err
		}
	}
	if err != nil && isStatus(err, 404) {
		me, meErr := o.CurrentUser(ctx)
		if meErr != nil {
			return nil, err
		}
		return []UserInfo{*me}, nil
	}
	var payload struct {
		Users []struct {
			User UserInfo `json:"user"`
		} `json:"users"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid people response: %v", err)
	}
	out := make([]UserInfo, 0, len(payload.Users))
	for _, entry := range payload.Users {
		if entry.User.ID != "" || entry.User.FullName != "" {
			out = append(out, entry.User)
		}
	}
	return out, nil
}

// OverallLoad fetches /overallLoad/api/json?depth=1.
func (o *Operations) OverallLoad(ctx context.Context) (*OverallLoad, error) {
	data, err := o.Client.GetJSON(ctx, "/overallLoad/api/json?depth=1")
	if err != nil {
		return nil, err
	}
	var out OverallLoad
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, validationError("invalid overallLoad response: %v", err)
	}
	return &out, nil
}

// QuietDown puts Jenkins into quiet-down mode (no new builds start).
func (o *Operations) QuietDown(ctx context.Context, reason string) error {
	apiPath := "/quietDown"
	if strings.TrimSpace(reason) != "" {
		apiPath += "?reason=" + url.QueryEscape(reason)
	}
	_, err := o.Client.PostForm(ctx, apiPath, nil)
	return err
}

// CancelQuietDown exits quiet-down mode.
func (o *Operations) CancelQuietDown(ctx context.Context) error {
	_, err := o.Client.PostForm(ctx, "/cancelQuietDown", nil)
	return err
}

// SafeRestart triggers a safe restart via POST /safeRestart.
func (o *Operations) SafeRestart(ctx context.Context) error {
	_, err := o.Client.PostForm(ctx, "/safeRestart", nil)
	return err
}

// InstallPlugin requests plugin installation via /pluginManager/installNecessaryPlugins.
func (o *Operations) InstallPlugin(ctx context.Context, shortName, version string) error {
	shortName = strings.TrimSpace(shortName)
	if shortName == "" {
		return apperr.New(apperr.KindUsage, "Plugin short name is required")
	}
	if strings.TrimSpace(version) == "" {
		version = "latest"
	}
	body := fmt.Sprintf(`<jenkins><install plugin="%s@%s" /></jenkins>`, shortName, version)
	_, err := o.Client.postWithBody(ctx, "/pluginManager/installNecessaryPlugins", "application/xml", []byte(body))
	return err
}

// Credentials lists system-store credential metadata (never secret values).
func (o *Operations) Credentials(ctx context.Context) ([]CredentialSummary, error) {
	const tree = "credentials[id,displayName,description,typeName]"
	data, err := o.Client.GetJSON(ctx, "/credentials/store/system/domain/_/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Credentials plugin API not available on this Jenkins")
		}
		return nil, err
	}
	var payload struct {
		Credentials []CredentialSummary `json:"credentials"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid credentials response: %v", err)
	}
	if payload.Credentials == nil {
		return []CredentialSummary{}, nil
	}
	return payload.Credentials, nil
}

// CredentialDomain describes a credentials domain under the system store.
type CredentialDomain struct {
	URLName     string `json:"urlName"`
	DisplayName string `json:"displayName,omitempty"`
	Description string `json:"description,omitempty"`
}

// FingerprintInfo describes a Jenkins artifact fingerprint (/fingerprint/{md5}/api/json).
type FingerprintInfo struct {
	FileName string `json:"fileName"`
	Hash     string `json:"hash"`
	Original *struct {
		Name   string `json:"name"`
		Number int    `json:"number"`
	} `json:"original,omitempty"`
	Usages []struct {
		Name string `json:"name"`
	} `json:"usages,omitempty"`
}

// Restart triggers an immediate restart via POST /restart.
func (o *Operations) Restart(ctx context.Context) error {
	_, err := o.Client.PostForm(ctx, "/restart", nil)
	return err
}

// ReloadConfig reloads Jenkins configuration from disk via POST /reload.
func (o *Operations) ReloadConfig(ctx context.Context) error {
	_, err := o.Client.PostForm(ctx, "/reload", nil)
	return err
}

// ScriptConsole executes a Groovy script on the Jenkins controller via POST /scriptText (admin only).
func (o *Operations) ScriptConsole(ctx context.Context, script string) (string, error) {
	if strings.TrimSpace(script) == "" {
		return "", apperr.New(apperr.KindUsage, "Groovy script cannot be empty")
	}
	form := url.Values{"script": {script}}
	raw, err := o.Client.postWithBody(ctx, "/scriptText", "application/x-www-form-urlencoded", []byte(form.Encode()))
	if err != nil {
		return "", err
	}
	return string(raw.Body), nil
}

// Fingerprint fetches artifact fingerprint metadata via /fingerprint/{md5}/api/json.
func (o *Operations) Fingerprint(ctx context.Context, md5 string) (*FingerprintInfo, error) {
	md5 = strings.TrimSpace(md5)
	if md5 == "" {
		return nil, apperr.New(apperr.KindUsage, "Fingerprint MD5 hash is required")
	}
	data, err := o.Client.GetJSON(ctx, "/fingerprint/"+encodeSegment(md5)+"/api/json")
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Fingerprint not found: %s", md5)
		}
		return nil, err
	}
	var out FingerprintInfo
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, validationError("invalid fingerprint response: %v", err)
	}
	return &out, nil
}

// CredentialDomains lists domains under the system credentials store.
func (o *Operations) CredentialDomains(ctx context.Context) ([]CredentialDomain, error) {
	const tree = "domains[urlName,displayName,description]"
	data, err := o.Client.GetJSON(ctx, "/credentials/store/system/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Credentials plugin API not available on this Jenkins")
		}
		return nil, err
	}
	var payload struct {
		Domains map[string]CredentialDomain `json:"domains"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid credential domains response: %v", err)
	}
	out := make([]CredentialDomain, 0, len(payload.Domains))
	for k, d := range payload.Domains {
		if d.URLName == "" {
			d.URLName = k
		}
		out = append(out, d)
	}
	return out, nil
}

// RawResponse is the outcome of a raw authenticated Jenkins API request.
type RawResponse struct {
	Status      int         `json:"status"`
	ContentType string      `json:"contentType,omitempty"`
	Location    string      `json:"location,omitempty"`
	Headers     http.Header `json:"-"`
	Body        []byte      `json:"-"`
}

// PluginInfo describes an installed Jenkins plugin.
type PluginInfo struct {
	ShortName string `json:"shortName"`
	LongName  string `json:"longName,omitempty"`
	Version   string `json:"version"`
	Active    bool   `json:"active"`
	Enabled   bool   `json:"enabled"`
	HasUpdate bool   `json:"hasUpdate"`
}

// ServerInfo describes top-level Jenkins controller status.
type ServerInfo struct {
	Version         string `json:"version,omitempty"`
	Mode            string `json:"mode,omitempty"`
	NodeDescription string `json:"nodeDescription,omitempty"`
	Description     string `json:"description,omitempty"`
	NumExecutors    int    `json:"numExecutors"`
	QuietingDown    bool   `json:"quietingDown"`
	UseSecurity     bool   `json:"useSecurity"`
}
