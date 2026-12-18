// Package jenkins talks to a Jenkins server's Blue Ocean REST and classic APIs.
package jenkins

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	neturl "net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
)

// Timeouts bound connection setup and the wait for response headers. The body
// is not time-limited so large console logs can finish; callers cancel through
// the request context.
const (
	dialTimeout   = 10 * time.Second
	headerTimeout = 30 * time.Second
	// idleTimeout aborts a response body that stops sending data.
	idleTimeout = 60 * time.Second
	// Responses larger than this are rejected so a hostile or broken server
	// (or a compression bomb) cannot exhaust memory.
	maxJSONBytes = 64 << 20
	maxTextBytes = 256 << 20
)

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }

// Client is a minimal Jenkins HTTP client.
type Client struct {
	baseURL    string
	authHeader string
	userAgent  string
	idle       time.Duration
	retries    int
	retryBase  time.Duration
	sleep      func(context.Context, time.Duration) error
	maxJSON    int64
	maxText    int64
	http       *http.Client
	noRedirect *http.Client
}

// NewClient builds a Client from config. It fails with a config error if the
// URL or credentials are missing.
func NewClient(cfg *config.Config, userAgent string) (*Client, error) {
	base, err := cfg.JenkinsURL()
	if err != nil {
		return nil, err
	}
	auth, err := cfg.AuthHeader()
	if err != nil {
		return nil, err
	}
	c := NewClientWith(base, auth, nil)
	c.userAgent = userAgent
	return c, nil
}

var (
	sharedTransport     http.RoundTripper
	sharedTransportOnce sync.Once
)

// defaultTransport is shared so the MCP server reuses pooled connections.
func defaultTransport() http.RoundTripper {
	sharedTransportOnce.Do(func() {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.DialContext = (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext
		t.ResponseHeaderTimeout = headerTimeout
		sharedTransport = t
	})
	return sharedTransport
}

// NewClientWith builds a Client from explicit values. A nil transport uses
// the default.
func NewClientWith(baseURL, authHeader string, transport http.RoundTripper) *Client {
	if transport == nil {
		transport = defaultTransport()
	}
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		authHeader: authHeader,
		userAgent:  "jk",
		idle:       idleTimeout,
		retries:    maxRetries,
		retryBase:  retryBaseDelay,
		sleep:      sleepContext,
		maxJSON:    maxJSONBytes,
		maxText:    maxTextBytes,
		http:       &http.Client{Transport: transport, CheckRedirect: guardRedirect},
		// POSTs must not follow redirects: Go would silently turn them into
		// GETs, and a redirect to /login means the request was rejected.
		noRedirect: &http.Client{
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

// guardRedirect keeps credentials from leaving the origin they were meant
// for. Go already drops the Authorization header when the host name changes;
// this also covers a changed port and refuses https to http downgrades.
func guardRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	first := via[0].URL
	if first.Scheme == "https" && req.URL.Scheme == "http" {
		return fmt.Errorf("refusing to follow a redirect from https to http (%s)", req.URL.Redacted())
	}
	upgrade := first.Scheme == "http" && req.URL.Scheme == "https"
	if !upgrade && first.Hostname() == req.URL.Hostname() && first.Port() != req.URL.Port() {
		req.Header.Del("Authorization")
	}
	return nil
}

// idleBody cancels the request when no data arrives for a while, so a stalled
// server cannot hang jk, without limiting how long a large log may take.
type idleBody struct {
	rc     io.ReadCloser
	timer  *time.Timer
	d      time.Duration
	cancel context.CancelFunc
	fired  atomic.Bool
}

func newIdleBody(rc io.ReadCloser, d time.Duration, cancel context.CancelFunc) *idleBody {
	b := &idleBody{rc: rc, d: d, cancel: cancel}
	b.timer = time.AfterFunc(d, func() {
		b.fired.Store(true)
		cancel()
	})
	return b
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	if n > 0 {
		b.timer.Reset(b.d)
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.timer.Stop()
	err := b.rc.Close()
	b.cancel()
	return err
}

const (
	// GETs are retried this many times after a transient failure.
	maxRetries     = 2
	retryBaseDelay = 400 * time.Millisecond
	maxRetryDelay  = 30 * time.Second
)

// retryableStatus reports statuses that mean "try again shortly".
func retryableStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// retryableError reports transport errors worth another attempt: resets,
// truncated headers and timeouts. Certificate problems, unknown hosts and
// policy refusals (such as an https to http redirect) will not fix themselves.
func retryableError(err error) bool {
	var cert x509.CertificateInvalidError
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var dns *net.DNSError
	switch {
	case errors.As(err, &cert), errors.As(err, &unknown), errors.As(err, &host):
		return false
	case errors.As(err, &dns):
		return dns.IsTemporary || dns.IsTimeout
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.ECONNREFUSED):
		return true
	}
	// url.Error is a net.Error for everything it wraps, including our own
	// refusal to follow a redirect, so look at what it wraps.
	var ue *neturl.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var op *net.OpError
	if errors.As(err, &op) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// retryDelay honors Retry-After (seconds or an HTTP date) and otherwise backs
// off exponentially, with a little jitter.
func (c *Client) retryDelay(attempt int, resp *http.Response) time.Duration {
	if resp != nil {
		if v := resp.Header.Get("Retry-After"); v != "" {
			if secs, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && secs >= 0 {
				return min(time.Duration(secs)*time.Second, maxRetryDelay)
			}
			if t, err := http.ParseTime(v); err == nil {
				return min(max(time.Until(t), 0), maxRetryDelay)
			}
		}
	}
	d := c.retryBase << attempt
	return d + time.Duration(rand.Int63n(int64(d/4)+1)) //nolint:gosec // jitter, not security
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Client) do(ctx context.Context, method, path, accept string) (*http.Response, string, error) {
	return c.doFollow(ctx, method, path, accept, method == http.MethodGet)
}

func (c *Client) doFollow(ctx context.Context, method, path, accept string, follow bool) (*http.Response, string, error) {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	url := c.baseURL + path
	retries := 0
	if method == http.MethodGet {
		retries = c.retries
	}
	for attempt := 0; ; attempt++ {
		resp, err := c.attempt(ctx, method, url, accept, follow)
		last := attempt >= retries
		switch {
		case err != nil && (last || ctx.Err() != nil || !retryableError(err)):
			e := apperr.Wrap(apperr.KindNetwork, err, "Failed to fetch from Jenkins: %v", err)
			e.URL = url
			return nil, url, e
		case err == nil && (last || !retryableStatus(resp.StatusCode)):
			return resp, url, nil
		}
		// Transient failure: wait, then try again.
		delay := c.retryDelay(attempt, resp)
		if resp != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			_ = resp.Body.Close()
		}
		if err := c.sleep(ctx, delay); err != nil {
			return nil, url, apperr.Wrap(apperr.KindNetwork, err, "Failed to fetch from Jenkins: %v", err)
		}
	}
}

// attempt sends one request. The returned body cancels the request when it
// goes quiet or is closed.
func (c *Client) attempt(ctx context.Context, method, url, accept string, follow bool) (*http.Response, error) {
	reqCtx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(reqCtx, method, url, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("Authorization", c.authHeader)
	req.Header.Set("User-Agent", c.userAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	client := c.http
	if !follow {
		client = c.noRedirect
	}
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = newIdleBody(resp.Body, c.idle, cancel)
	return resp, nil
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

func (c *Client) read(ctx context.Context, path, accept string, limit int64) ([]byte, error) {
	resp, url, err := c.do(ctx, http.MethodGet, path, accept)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(resp, http.MethodGet, url); err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		msg := fmt.Sprintf("Failed to read response: %v", err)
		if ib, ok := resp.Body.(*idleBody); ok && ib.fired.Load() {
			msg = fmt.Sprintf("Jenkins stopped sending data for %s", c.idle)
		}
		return nil, &apperr.Error{Kind: apperr.KindNetwork, Message: msg, URL: url, Err: err}
	}
	if int64(len(body)) > limit {
		return nil, &apperr.Error{Kind: apperr.KindNetwork, Message: fmt.Sprintf("Response from Jenkins is larger than %d MB; refusing to read it", limit>>20), URL: url}
	}
	return body, nil
}

// ProbeResult is the outcome of a single unfollowed GET.
type ProbeResult struct {
	Status   int
	Location string
	Header   http.Header
}

// Probe sends one GET without following redirects and reports the status,
// without treating error statuses as failures. It exists for diagnostics.
func (c *Client) Probe(ctx context.Context, path string) (ProbeResult, error) {
	resp, _, err := c.doFollow(ctx, http.MethodGet, path, "application/json", false)
	if err != nil {
		return ProbeResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return ProbeResult{Status: resp.StatusCode, Location: resp.Header.Get("Location"), Header: resp.Header}, nil
}

// Stream sends a GET and hands the response body to fn without buffering it.
// There is no size limit; a body that stops sending data for the idle timeout
// still aborts. Use it for large console logs.
func (c *Client) Stream(ctx context.Context, path, accept string, fn func(io.Reader) error) error {
	resp, url, err := c.do(ctx, http.MethodGet, path, accept)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(resp, http.MethodGet, url); err != nil {
		return err
	}
	if err := fn(resp.Body); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if ib, ok := resp.Body.(*idleBody); ok && ib.fired.Load() {
			return &apperr.Error{Kind: apperr.KindNetwork, Message: fmt.Sprintf("Jenkins stopped sending data for %s", c.idle), URL: url, Err: err}
		}
		return err
	}
	return nil
}

// GetJSON fetches a JSON document.
func (c *Client) GetJSON(ctx context.Context, path string) ([]byte, error) {
	return c.read(ctx, path, "application/json", c.maxJSON)
}

// GetText fetches a plain text document (console logs).
func (c *Client) GetText(ctx context.Context, path string) (string, error) {
	b, err := c.read(ctx, path, "text/plain", c.maxText)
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
		// Jenkins answers an accepted action with 302 or 303. A permanent or
		// method-preserving redirect means the base URL is wrong (for example
		// http where the server wants https) and nothing was done.
		if resp.StatusCode != http.StatusFound && resp.StatusCode != http.StatusSeeOther {
			return &apperr.Error{
				Kind:       apperr.KindNetwork,
				Message:    fmt.Sprintf("Jenkins redirected the request (HTTP %d) to %s; check jenkinsUrl in your config", resp.StatusCode, resp.Header.Get("Location")),
				URL:        url,
				StatusCode: resp.StatusCode,
			}
		}
		return nil
	}
	return statusError(resp, http.MethodPost, url)
}
