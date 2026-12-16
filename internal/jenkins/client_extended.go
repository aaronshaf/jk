package jenkins

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
)

// DoRaw sends an authenticated HTTP request to Jenkins and returns the raw
// response status, headers, and body (bounded by maxText).
func (c *Client) DoRaw(ctx context.Context, method, path, contentType string, body []byte, accept string) (*RawResponse, error) {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	fullURL := c.baseURL + path
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}

	reqCtx, cancel := context.WithCancel(ctx)
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, fullURL, bodyReader)
	if err != nil {
		cancel()
		return nil, apperr.Wrap(apperr.KindUsage, err, "Invalid request: %v", err)
	}
	req.Header.Set("Authorization", c.authHeader)
	req.Header.Set("User-Agent", c.userAgent)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}

	client := c.http
	if method != http.MethodGet && method != http.MethodHead {
		client = c.noRedirect
	}
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		e := apperr.Wrap(apperr.KindNetwork, err, "Failed to fetch from Jenkins: %v", err)
		e.URL = fullURL
		return nil, e
	}
	resp.Body = newIdleBody(resp.Body, c.idle, cancel)
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(resp.Body, c.maxText+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &apperr.Error{Kind: apperr.KindNetwork, Message: fmt.Sprintf("Failed to read response: %v", err), URL: fullURL, Err: err}
	}
	if int64(len(data)) > c.maxText {
		return nil, &apperr.Error{Kind: apperr.KindNetwork, Message: fmt.Sprintf("Response from Jenkins is larger than %d MB; refusing to read it", c.maxText>>20), URL: fullURL}
	}

	return &RawResponse{
		Status:      resp.StatusCode,
		ContentType: resp.Header.Get("Content-Type"),
		Location:    resp.Header.Get("Location"),
		Headers:     resp.Header.Clone(),
		Body:        data,
	}, nil
}

// PostForm sends a POST with optional URL-encoded form data and returns the
// Location header (if any). Accepts 2xx and 302/303 redirects (rejecting login
// redirects).
func (c *Client) PostForm(ctx context.Context, path string, form url.Values) (string, error) {
	var body []byte
	contentType := ""
	if len(form) > 0 {
		body = []byte(form.Encode())
		contentType = "application/x-www-form-urlencoded"
	}
	raw, err := c.DoRaw(ctx, http.MethodPost, path, contentType, body, "application/json, text/plain;q=0.9, */*;q=0.8")
	if err != nil {
		return "", err
	}
	fullURL := c.baseURL + path
	if !strings.HasPrefix(path, "/") {
		fullURL = c.baseURL + "/" + path
	}
	if raw.Status >= 300 && raw.Status < 400 {
		loc := schemeHost.ReplaceAllString(raw.Location, "")
		if loginRedirect.MatchString(loc) {
			return "", &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication failed: redirected to login page. Check your username and API token.", URL: fullURL, StatusCode: raw.Status}
		}
		if raw.Status != http.StatusFound && raw.Status != http.StatusSeeOther {
			return "", &apperr.Error{
				Kind:       apperr.KindNetwork,
				Message:    fmt.Sprintf("Jenkins redirected the request (HTTP %d) to %s; check jenkinsUrl in your config", raw.Status, raw.Location),
				URL:        fullURL,
				StatusCode: raw.Status,
			}
		}
		return raw.Location, nil
	}
	if raw.Status == http.StatusUnauthorized {
		return "", &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication failed. Check your username and API token.", URL: fullURL, StatusCode: 401}
	}
	if raw.Status == http.StatusForbidden {
		return "", &apperr.Error{Kind: apperr.KindAuth, Message: "Permission denied. Your API token may not have write access.", URL: fullURL, StatusCode: 403}
	}
	if raw.Status < 200 || raw.Status >= 300 {
		return "", &apperr.Error{
			Kind:       apperr.KindNetwork,
			Message:    fmt.Sprintf("HTTP %d: %s", raw.Status, http.StatusText(raw.Status)),
			URL:        fullURL,
			StatusCode: raw.Status,
		}
	}
	return raw.Location, nil
}

// PostJSON sends a POST with a JSON body and checks status/redirects.
func (c *Client) PostJSON(ctx context.Context, path string, body []byte) error {
	if len(body) == 0 {
		body = []byte("{}")
	}
	raw, err := c.DoRaw(ctx, http.MethodPost, path, "application/json", body, "application/json")
	if err != nil {
		return err
	}
	fullURL := c.baseURL + path
	if !strings.HasPrefix(path, "/") {
		fullURL = c.baseURL + "/" + path
	}
	if raw.Status >= 300 && raw.Status < 400 {
		loc := schemeHost.ReplaceAllString(raw.Location, "")
		if loginRedirect.MatchString(loc) {
			return &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication failed: redirected to login page. Check your username and API token.", URL: fullURL, StatusCode: raw.Status}
		}
		if raw.Status != http.StatusFound && raw.Status != http.StatusSeeOther {
			return &apperr.Error{
				Kind:       apperr.KindNetwork,
				Message:    fmt.Sprintf("Jenkins redirected the request (HTTP %d) to %s; check jenkinsUrl in your config", raw.Status, raw.Location),
				URL:        fullURL,
				StatusCode: raw.Status,
			}
		}
		return nil
	}
	if raw.Status == http.StatusUnauthorized {
		return &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication failed. Check your username and API token.", URL: fullURL, StatusCode: 401}
	}
	if raw.Status == http.StatusForbidden {
		return &apperr.Error{Kind: apperr.KindAuth, Message: "Permission denied. Your API token may not have write access.", URL: fullURL, StatusCode: 403}
	}
	if raw.Status < 200 || raw.Status >= 300 {
		msg := fmt.Sprintf("HTTP %d: %s", raw.Status, http.StatusText(raw.Status))
		if detail := strings.TrimSpace(string(raw.Body)); detail != "" && len(detail) < 300 {
			msg += " (" + detail + ")"
		}
		return &apperr.Error{
			Kind:       apperr.KindNetwork,
			Message:    msg,
			URL:        fullURL,
			StatusCode: raw.Status,
		}
	}
	return nil
}

// FetchCrumb queries /crumbIssuer/api/json for CSRF protection headers.
func (c *Client) FetchCrumb(ctx context.Context) (field, value string, err error) {
	data, err := c.GetJSON(ctx, "/crumbIssuer/api/json")
	if err != nil {
		return "", "", err
	}
	var payload struct {
		CrumbRequestField string `json:"crumbRequestField"`
		Crumb             string `json:"crumb"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return "", "", validationError("invalid crumb response: %v", err)
	}
	return payload.CrumbRequestField, payload.Crumb, nil
}
