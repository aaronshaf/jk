package jenkins

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
)

func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewClientWith(srv.URL+"/", "Basic abc", nil)
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func kindOf(err error) apperr.Kind {
	e, _ := apperr.As(err)
	if e == nil {
		return -1
	}
	return e.Kind
}

func TestClientSendsAuthAndAccept(t *testing.T) {
	var gotAuth, gotAccept, gotPath string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotAccept, gotPath = r.Header.Get("Authorization"), r.Header.Get("Accept"), r.URL.Path
		_, _ = w.Write([]byte(`[]`))
	})
	if _, err := c.GetJSON(context.Background(), "x/y"); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Basic abc" || gotAccept != "application/json" || gotPath != "/x/y" {
		t.Errorf("auth=%q accept=%q path=%q", gotAuth, gotAccept, gotPath)
	}
	if _, err := c.GetText(context.Background(), "/t"); err != nil || gotAccept != "text/plain" {
		t.Errorf("text accept = %q, err %v", gotAccept, err)
	}
}

func TestClientStatusMapping(t *testing.T) {
	cases := []struct {
		status int
		kind   apperr.Kind
		msg    string
	}{
		{401, apperr.KindAuth, "Authentication failed"},
		{403, apperr.KindAuth, "Permission denied. Check your API token permissions."},
		{404, apperr.KindNetwork, "HTTP 404: Not Found"},
		{500, apperr.KindNetwork, "HTTP 500: Internal Server Error"},
		{418, apperr.KindNetwork, "HTTP 418: I'm a teapot"},
	}
	for _, c := range cases {
		cl := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.status)
		})
		_, err := cl.GetJSON(context.Background(), "/p")
		if kindOf(err) != c.kind || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("status %d: err = %v", c.status, err)
		}
		if ae, _ := apperr.As(err); ae.URL == "" {
			t.Errorf("status %d: URL missing", c.status)
		}
	}
}

func TestClientGetFollowsRedirects(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("done"))
	})
	got, err := c.GetText(context.Background(), "/start")
	if err != nil || got != "done" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestClientPost(t *testing.T) {
	var methods []string
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/ok":
		case "/accepted":
			w.Header().Set("Location", "http://jenkins.example.com/job/x/1/")
			w.WriteHeader(302)
		case "/login":
			w.Header().Set("Location", "http://jenkins.example.com/login?from=%2Fx")
			w.WriteHeader(302)
		case "/signin":
			w.Header().Set("Location", "/signin")
			w.WriteHeader(303)
		case "/loginish":
			w.Header().Set("Location", "/login-help")
			w.WriteHeader(302)
		case "/forbidden":
			w.WriteHeader(403)
		case "/missing":
			w.WriteHeader(404)
		}
	})
	ctx := context.Background()
	for _, p := range []string{"/ok", "/accepted", "/loginish"} {
		if err := c.Post(ctx, p); err != nil {
			t.Errorf("POST %s: %v", p, err)
		}
	}
	for _, p := range []string{"/login", "/signin"} {
		if err := c.Post(ctx, p); kindOf(err) != apperr.KindAuth || !strings.Contains(err.Error(), "redirected to login page") {
			t.Errorf("POST %s: %v", p, err)
		}
	}
	if err := c.Post(ctx, "/forbidden"); kindOf(err) != apperr.KindAuth || !strings.Contains(err.Error(), "write access") {
		t.Errorf("forbidden: %v", err)
	}
	if err := c.Post(ctx, "/missing"); !isStatus(err, 404) {
		t.Errorf("missing: %v", err)
	}
	for _, m := range methods {
		if !strings.HasPrefix(m, "POST ") {
			t.Errorf("redirect was followed as %q", m)
		}
	}
}

func TestClientTransportAndCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	c := NewClientWith(srv.URL, "x", nil)
	c.sleep = func(context.Context, time.Duration) error { return nil }

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.GetText(ctx, "/slow"); err == nil {
		t.Error("expected error from cancelled request")
	}
	srv.CloseClientConnections()
	srv.Close()
	_, err := c.GetText(context.Background(), "/gone")
	if kindOf(err) != apperr.KindNetwork || !strings.Contains(err.Error(), "Failed to fetch from Jenkins") {
		t.Errorf("closed server: %v", err)
	}
	if apperr.ExitCode(err) != apperr.ExitNetwork {
		t.Errorf("exit = %d", apperr.ExitCode(err))
	}
	if err := c.Post(context.Background(), "/gone"); kindOf(err) != apperr.KindNetwork {
		t.Errorf("POST closed server: %v", err)
	}
	if _, err := NewClientWith("http://x", "a", nil).GetText(context.Background(), "/\x7f"); err == nil {
		t.Error("invalid URL should fail")
	}
}

func TestBaseURLTrimmed(t *testing.T) {
	if NewClientWith("https://j.example.com///", "a", nil).BaseURL() != "https://j.example.com" {
		t.Error("trailing slash should be trimmed")
	}
}
