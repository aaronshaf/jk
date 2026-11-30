// Package jenkins talks to a Jenkins server's Blue Ocean REST and classic APIs.
package jenkins

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
)

const requestTimeout = 30 * time.Second

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }

// Client is a minimal Jenkins HTTP client.
type Client struct {
	baseURL    string
	authHeader string
	http       *http.Client
	noRedirect *http.Client
}

// NewClient builds a Client from config. It fails with a config error if the
// URL or credentials are missing.
func NewClient(cfg *config.Config) (*Client, error) {
	base, err := cfg.JenkinsURL()
	if err != nil {
		return nil, err
	}
	auth, err := cfg.AuthHeader()
	if err != nil {
		return nil, err
	}
	return NewClientWith(base, auth, nil), nil
}

// NewClientWith builds a Client from explicit values. A nil transport uses
// the default.
func NewClientWith(baseURL, authHeader string, transport http.RoundTripper) *Client {
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		authHeader: authHeader,
		http:       &http.Client{Timeout: requestTimeout, Transport: transport},
		// POSTs must not follow redirects: Go would silently turn them into
		// GETs, and a redirect to /login means the request was rejected.
		noRedirect: &http.Client{
			Timeout:   requestTimeout,
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// BaseURL is the Jenkins base URL without a trailing slash.
func (c *Client) BaseURL() string { return c.baseURL }

var loginRedirect = regexp.MustCompile(`^/(login|signin)(/|\?|$)`)
var schemeHost = regexp.MustCompile(`^https?://[^/]+`)

func (c *Client) do(ctx context.Context, method, path, accept string) (*http.Response, string, error) {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	url := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, url, apperr.Wrap(apperr.KindNetwork, err, "Failed to build request: %v", err)
	}
	req.Header.Set("Authorization", c.authHeader)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	client := c.http
	if method == http.MethodPost {
		client = c.noRedirect
	}
	resp, err := client.Do(req)
	if err != nil {
		e := apperr.Wrap(apperr.KindNetwork, err, "Failed to fetch from Jenkins: %v", err)
		e.URL = url
		return nil, url, e
	}
	return resp, url, nil
}

func statusError(resp *http.Response, method, url string) error {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication failed. Check your username and API token.", URL: url, StatusCode: 401}
	case http.StatusForbidden:
		msg := "Permission denied. Check your API token permissions."
		if method == http.MethodPost {
			msg = "Permission denied. Your API token may not have write access."
		}
		return &apperr.Error{Kind: apperr.KindAuth, Message: msg, URL: url, StatusCode: 403}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &apperr.Error{
			Kind:       apperr.KindNetwork,
			Message:    fmt.Sprintf("HTTP %d: %s", resp.StatusCode, http.StatusText(resp.StatusCode)),
			URL:        url,
			StatusCode: resp.StatusCode,
		}
	}
	return nil
}

func (c *Client) read(ctx context.Context, path, accept string) ([]byte, error) {
	resp, url, err := c.do(ctx, http.MethodGet, path, accept)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(resp, http.MethodGet, url); err != nil {
		return nil, err
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, err
		}
		return nil, &apperr.Error{Kind: apperr.KindNetwork, Message: fmt.Sprintf("Failed to read response: %v", err), URL: url, Err: err}
	}
	return body, nil
}

// GetJSON fetches a JSON document.
func (c *Client) GetJSON(ctx context.Context, path string) ([]byte, error) {
	return c.read(ctx, path, "application/json")
}

// GetText fetches a plain text document (console logs).
func (c *Client) GetText(ctx context.Context, path string) (string, error) {
	b, err := c.read(ctx, path, "text/plain")
	return string(b), err
}

// Post sends a POST. A redirect to a login page is an auth failure; any other
// redirect means Jenkins accepted the action.
func (c *Client) Post(ctx context.Context, path string) error {
	resp, url, err := c.do(ctx, http.MethodPost, path, "text/plain")
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := schemeHost.ReplaceAllString(resp.Header.Get("Location"), "")
		if loginRedirect.MatchString(loc) {
			return &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication failed: redirected to login page. Check your username and API token.", URL: url, StatusCode: resp.StatusCode}
		}
		return nil
	}
	return statusError(resp, http.MethodPost, url)
}
