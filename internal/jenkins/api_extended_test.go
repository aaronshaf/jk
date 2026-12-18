package jenkins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
)

// All servers in this file are httptest servers on localhost. Nothing here
// reads user config or contacts a real Jenkins.

const (
	extJob       = "pipelines/Team/sample_job"
	extBuild     = "pipelines/Team/sample_job/5"
	extJobPath   = "/job/Team/job/sample_job"
	extBuildPath = "/job/Team/job/sample_job/5"
)

var extCtx = context.Background()

func extOps(t *testing.T, h http.HandlerFunc) *Operations {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewClientWith(srv.URL, "Basic dGVzdDp0ZXN0", nil)
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return &Operations{Client: c}
}

// extMux answers only the listed "METHOD /path" keys. Any other request fails the test.
func extMux(t *testing.T, routes map[string]http.HandlerFunc) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		h, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			t.Errorf("unexpected request %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}
}

func extJSON(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}
}

func extStatus(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

// extFound answers like Jenkins does after an accepted POST: a 302 to location.
func extFound(location string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if location != "" {
			w.Header().Set("Location", location)
		}
		w.WriteHeader(http.StatusFound)
	}
}

func extForm(r *http.Request) url.Values {
	_ = r.ParseForm()
	return r.PostForm
}

func extKind(t *testing.T, err error, want apperr.Kind) {
	t.Helper()
	if got := kindOf(err); got != want {
		t.Fatalf("error %v: kind %d, want %d", err, got, want)
	}
}

// discard turns a (value, error) call into a plain error for table tests.
func discard[T any](_ T, err error) error { return err }

type extCase struct {
	name string
	call func(ctx context.Context, o *Operations) error
}

// extNotFoundCases are the endpoints that turn a 404 into KindNotFound.
func extNotFoundCases() []extCase {
	return []extCase{
		{"Jobs folder", func(ctx context.Context, o *Operations) error { return discard(o.Jobs(ctx, "pipelines/Team")) }},
		{"JobDetail", func(ctx context.Context, o *Operations) error { return discard(o.JobDetail(ctx, extJob)) }},
		{"JobConfigXML", func(ctx context.Context, o *Operations) error { return discard(o.JobConfigXML(ctx, extJob)) }},
		{"SetJobEnabled", func(ctx context.Context, o *Operations) error { return o.SetJobEnabled(ctx, extJob, true) }},
		{"Trigger", func(ctx context.Context, o *Operations) error { return discard(o.Trigger(ctx, extJob, nil)) }},
		{"Trigger with params", func(ctx context.Context, o *Operations) error {
			return discard(o.Trigger(ctx, extJob, map[string]string{"A": "1"}))
		}},
		{"QueueItem", func(ctx context.Context, o *Operations) error { return discard(o.QueueItem(ctx, 9)) }},
		{"CancelQueueItem", func(ctx context.Context, o *Operations) error { return o.CancelQueueItem(ctx, 9) }},
		{"WaitForQueueBuild", func(ctx context.Context, o *Operations) error {
			return discard(o.WaitForQueueBuild(ctx, 9, false, time.Millisecond))
		}},
		{"BuildInfo", func(ctx context.Context, o *Operations) error { return discard(o.BuildInfo(ctx, extBuild)) }},
		{"SetBuildDescription", func(ctx context.Context, o *Operations) error {
			return o.SetBuildDescription(ctx, extBuild, "x")
		}},
		{"ToggleKeepLog", func(ctx context.Context, o *Operations) error { return o.ToggleKeepLog(ctx, extBuild) }},
		{"DownloadArtifact", func(ctx context.Context, o *Operations) error {
			return o.DownloadArtifact(ctx, extBuild, "a.txt", io.Discard)
		}},
		{"StreamBuildConsole", func(ctx context.Context, o *Operations) error {
			return o.StreamBuildConsole(ctx, extBuild, io.Discard)
		}},
		{"ProgressiveConsole", func(ctx context.Context, o *Operations) error {
			return discard(o.ProgressiveConsole(ctx, extBuild, 0))
		}},
		{"TestReport", func(ctx context.Context, o *Operations) error { return discard(o.TestReport(ctx, extBuild)) }},
		{"WFAPIDescribe", func(ctx context.Context, o *Operations) error { return discard(o.WFAPIDescribe(ctx, extBuild)) }},
		{"PendingInputs", func(ctx context.Context, o *Operations) error { return discard(o.PendingInputs(ctx, extBuild)) }},
		{"ProceedInput", func(ctx context.Context, o *Operations) error { return o.ProceedInput(ctx, extBuild, "ok") }},
		{"AbortInput", func(ctx context.Context, o *Operations) error { return o.AbortInput(ctx, extBuild, "ok") }},
		{"SubmitInput with params", func(ctx context.Context, o *Operations) error {
			return o.SubmitInput(ctx, extBuild, "ok", map[string]string{"A": "1"})
		}},
		{"WFAPINodeLog", func(ctx context.Context, o *Operations) error {
			return discard(o.WFAPINodeLog(ctx, extBuild, "3"))
		}},
		{"DeleteBuild", func(ctx context.Context, o *Operations) error { return o.DeleteBuild(ctx, extBuild) }},
		{"TermBuild", func(ctx context.Context, o *Operations) error { return o.TermBuild(ctx, extBuild) }},
		{"KillBuild", func(ctx context.Context, o *Operations) error { return o.KillBuild(ctx, extBuild) }},
		{"UpdateJobConfigXML", func(ctx context.Context, o *Operations) error {
			return o.UpdateJobConfigXML(ctx, extJob, "<project/>")
		}},
		{"RenameJob", func(ctx context.Context, o *Operations) error { return o.RenameJob(ctx, extJob, "new") }},
		{"DeleteJob", func(ctx context.Context, o *Operations) error { return o.DeleteJob(ctx, extJob) }},
		{"AgentDetail", func(ctx context.Context, o *Operations) error { return discard(o.AgentDetail(ctx, "agent-1")) }},
		{"AgentConfigXML", func(ctx context.Context, o *Operations) error {
			return discard(o.AgentConfigXML(ctx, "agent-1"))
		}},
		{"LaunchAgent", func(ctx context.Context, o *Operations) error { return o.LaunchAgent(ctx, "agent-1") }},
		{"DeleteAgent", func(ctx context.Context, o *Operations) error { return o.DeleteAgent(ctx, "agent-1") }},
		{"ToggleAgentOffline", func(ctx context.Context, o *Operations) error {
			return o.ToggleAgentOffline(ctx, "agent-1", "")
		}},
		{"LabelDetail", func(ctx context.Context, o *Operations) error { return discard(o.LabelDetail(ctx, "linux")) }},
		{"ViewDetail", func(ctx context.Context, o *Operations) error { return discard(o.ViewDetail(ctx, "All")) }},
		{"AddJobToView", func(ctx context.Context, o *Operations) error { return o.AddJobToView(ctx, "All", "job") }},
		{"RemoveJobFromView", func(ctx context.Context, o *Operations) error {
			return o.RemoveJobFromView(ctx, "All", "job")
		}},
		{"DeleteView", func(ctx context.Context, o *Operations) error { return o.DeleteView(ctx, "All") }},
		{"UserDetail", func(ctx context.Context, o *Operations) error { return discard(o.UserDetail(ctx, "alice")) }},
		{"Credentials", func(ctx context.Context, o *Operations) error { return discard(o.Credentials(ctx)) }},
	}
}

// extAllCases are every endpoint that returns an error for a failing status.
// RawAPI is left out because it hands back the raw response instead of failing.
func extAllCases() []extCase {
	cases := extNotFoundCases()
	return append(cases,
		extCase{"Jobs root", func(ctx context.Context, o *Operations) error { return discard(o.Jobs(ctx, "")) }},
		extCase{"Queue", func(ctx context.Context, o *Operations) error { return discard(o.Queue(ctx)) }},
		extCase{"Agents", func(ctx context.Context, o *Operations) error { return discard(o.Agents(ctx)) }},
		extCase{"Views", func(ctx context.Context, o *Operations) error { return discard(o.Views(ctx)) }},
		extCase{"Plugins", func(ctx context.Context, o *Operations) error { return discard(o.Plugins(ctx)) }},
		extCase{"ServerInfo", func(ctx context.Context, o *Operations) error { return discard(o.ServerInfo(ctx)) }},
		extCase{"CurrentUser", func(ctx context.Context, o *Operations) error { return discard(o.CurrentUser(ctx)) }},
		extCase{"People", func(ctx context.Context, o *Operations) error { return discard(o.People(ctx)) }},
		extCase{"OverallLoad", func(ctx context.Context, o *Operations) error { return discard(o.OverallLoad(ctx)) }},
		extCase{"QuietDown", func(ctx context.Context, o *Operations) error { return o.QuietDown(ctx, "") }},
		extCase{"CancelQuietDown", func(ctx context.Context, o *Operations) error { return o.CancelQuietDown(ctx) }},
		extCase{"SafeRestart", func(ctx context.Context, o *Operations) error { return o.SafeRestart(ctx) }},
		extCase{"CreateJob", func(ctx context.Context, o *Operations) error { return o.CreateJob(ctx, "", "job", "<project/>") }},
		extCase{"CopyJob", func(ctx context.Context, o *Operations) error { return o.CopyJob(ctx, "", "new", "old") }},
		extCase{"CreateView", func(ctx context.Context, o *Operations) error { return o.CreateView(ctx, "v") }},
		extCase{"InstallPlugin", func(ctx context.Context, o *Operations) error { return o.InstallPlugin(ctx, "git", "") }},
		extCase{"FetchCrumb", func(ctx context.Context, o *Operations) error {
			_, _, err := o.Client.FetchCrumb(ctx)
			return err
		}},
		extCase{"PostJSON", func(ctx context.Context, o *Operations) error {
			return o.Client.PostJSON(ctx, "/x", nil)
		}},
	)
}

// --- client_extended.go ---

func TestExtDoRawShapesRequestAndResponse(t *testing.T) {
	var gotMethod, gotPath, gotCT, gotAccept, gotUA, gotAuth, gotBody string
	o := extOps(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotCT, gotAccept = r.Header.Get("Content-Type"), r.Header.Get("Accept")
		gotUA, gotAuth = r.Header.Get("User-Agent"), r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("X-Custom", "yes")
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "hi")
	})
	raw, err := o.Client.DoRaw(extCtx, " post ", "x/y", "application/json", []byte(`{"a":1}`), "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotPath != "/x/y" {
		t.Fatalf("got %s %s, want POST /x/y", gotMethod, gotPath)
	}
	if gotCT != "application/json" || gotAccept != "text/plain" || gotBody != `{"a":1}` {
		t.Fatalf("ct=%q accept=%q body=%q", gotCT, gotAccept, gotBody)
	}
	if gotUA != "jk" || gotAuth != "Basic dGVzdDp0ZXN0" {
		t.Fatalf("ua=%q auth=%q", gotUA, gotAuth)
	}
	if raw.Status != http.StatusCreated || raw.ContentType != "text/plain" || raw.Headers.Get("X-Custom") != "yes" || string(raw.Body) != "hi" {
		t.Fatalf("unexpected raw response: %+v body=%q", raw, raw.Body)
	}
}

func TestExtDoRawDefaultsMethodAndAddsLeadingSlash(t *testing.T) {
	o := extOps(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/json" {
			t.Errorf("got %s %s, want GET /api/json", r.Method, r.URL.Path)
		}
	})
	if _, err := o.Client.DoRaw(extCtx, "", "api/json", "", nil, ""); err != nil {
		t.Fatal(err)
	}
}

func TestExtDoRawRejectsInvalidMethod(t *testing.T) {
	o := extOps(t, extStatus(200))
	_, err := o.Client.DoRaw(extCtx, "GE T", "/x", "", nil, "")
	extKind(t, err, apperr.KindUsage)
}

func TestExtDoRawGETFollowsRedirectButPOSTDoesNot(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /a":  extFound("/b"),
		"GET /b":  func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "landed") },
		"POST /p": extFound("/elsewhere"),
	}))
	raw, err := o.Client.DoRaw(extCtx, http.MethodGet, "/a", "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if raw.Status != http.StatusOK || string(raw.Body) != "landed" {
		t.Fatalf("GET did not follow redirect: status %d body %q", raw.Status, raw.Body)
	}
	raw, err = o.Client.DoRaw(extCtx, http.MethodPost, "/p", "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if raw.Status != http.StatusFound || raw.Location != "/elsewhere" {
		t.Fatalf("POST should return the 302 unfollowed: status %d location %q", raw.Status, raw.Location)
	}
}

func TestExtDoRawNetworkFailureIsNetworkError(t *testing.T) {
	srv := httptest.NewServer(extStatus(200))
	base := srv.URL
	srv.Close()
	c := NewClientWith(base, "Basic x", nil)
	_, err := c.DoRaw(extCtx, http.MethodGet, "/x", "", nil, "")
	extKind(t, err, apperr.KindNetwork)
	if e, _ := apperr.As(err); e == nil || e.URL != base+"/x" {
		t.Fatalf("expected URL on error, got %v", err)
	}
}

func TestExtDoRawCanceledContextFails(t *testing.T) {
	o := extOps(t, extStatus(200))
	ctx, cancel := context.WithCancel(extCtx)
	cancel()
	_, err := o.Client.DoRaw(ctx, http.MethodGet, "/x", "", nil, "")
	extKind(t, err, apperr.KindNetwork)
}

func TestExtDoRawRefusesOversizedBody(t *testing.T) {
	o := extOps(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", 16))
	})
	o.Client.maxText = 8
	_, err := o.Client.DoRaw(extCtx, http.MethodGet, "/big", "", nil, "")
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("want size error, got %v", err)
	}
}

func TestExtPostFormEncodesFormAndReturnsLocation(t *testing.T) {
	var gotCT string
	var gotForm url.Values
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /p": func(w http.ResponseWriter, r *http.Request) {
			gotCT = r.Header.Get("Content-Type")
			gotForm = extForm(r)
			w.Header().Set("Location", "/queue/item/7/")
			w.WriteHeader(http.StatusSeeOther)
		},
	}))
	loc, err := o.Client.PostForm(extCtx, "/p", url.Values{"a": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	if loc != "/queue/item/7/" || gotCT != "application/x-www-form-urlencoded" || gotForm.Get("a") != "1" {
		t.Fatalf("loc=%q ct=%q form=%v", loc, gotCT, gotForm)
	}
}

func TestExtPostFormNilFormSendsNoBody(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /p": func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if len(b) != 0 || r.Header.Get("Content-Type") != "" {
				t.Errorf("expected empty body and no content type, got %q / %q", b, r.Header.Get("Content-Type"))
			}
			w.WriteHeader(http.StatusOK)
		},
	}))
	loc, err := o.Client.PostForm(extCtx, "/p", nil)
	if err != nil || loc != "" {
		t.Fatalf("loc=%q err=%v", loc, err)
	}
}

func TestExtPostFormRedirects(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		location string
		kind     apperr.Kind
		ok       bool
	}{
		{"302 accepted", http.StatusFound, "/done", 0, true},
		{"303 accepted", http.StatusSeeOther, "/done", 0, true},
		{"302 to login", http.StatusFound, "/login?from=/job", apperr.KindAuth, false},
		{"303 to absolute signin", http.StatusSeeOther, "http://jenkins.test/signin", apperr.KindAuth, false},
		{"301 is a misconfigured base URL", http.StatusMovedPermanently, "/moved", apperr.KindNetwork, false},
		{"307 keeps method, refused", http.StatusTemporaryRedirect, "/x", apperr.KindNetwork, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := extOps(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", tc.location)
				w.WriteHeader(tc.status)
			})
			loc, err := o.Client.PostForm(extCtx, "/p", nil)
			if tc.ok {
				if err != nil || loc != tc.location {
					t.Fatalf("loc=%q err=%v", loc, err)
				}
				return
			}
			extKind(t, err, tc.kind)
		})
	}
}

func TestExtPostFormStatusMapping(t *testing.T) {
	t.Run("401", func(t *testing.T) {
		o := extOps(t, extStatus(401))
		_, err := o.Client.PostForm(extCtx, "/p", nil)
		extKind(t, err, apperr.KindAuth)
		if e, _ := apperr.As(err); e.StatusCode != 401 {
			t.Fatalf("status %d", e.StatusCode)
		}
	})
	t.Run("403 mentions write access", func(t *testing.T) {
		o := extOps(t, extStatus(403))
		_, err := o.Client.PostForm(extCtx, "/p", nil)
		extKind(t, err, apperr.KindAuth)
		if !strings.Contains(err.Error(), "write access") {
			t.Fatalf("message: %v", err)
		}
	})
	t.Run("500 is a network error with status", func(t *testing.T) {
		o := extOps(t, extStatus(500))
		_, err := o.Client.PostForm(extCtx, "/p", nil)
		extKind(t, err, apperr.KindNetwork)
		if !isStatus(err, 500) {
			t.Fatalf("want status 500, got %v", err)
		}
	})
	t.Run("2xx other than redirect is success", func(t *testing.T) {
		o := extOps(t, extStatus(204))
		if _, err := o.Client.PostForm(extCtx, "/p", nil); err != nil {
			t.Fatal(err)
		}
	})
}

func TestExtPostJSONSendsDefaultBody(t *testing.T) {
	var gotBody, gotCT string
	o := extOps(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody, gotCT = string(b), r.Header.Get("Content-Type")
		w.WriteHeader(http.StatusOK)
	})
	if err := o.Client.PostJSON(extCtx, "/p", nil); err != nil {
		t.Fatal(err)
	}
	if gotBody != "{}" || gotCT != "application/json" {
		t.Fatalf("body=%q ct=%q", gotBody, gotCT)
	}
}

func TestExtPostJSONStatusMapping(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		location string
		kind     apperr.Kind
		contains string
	}{
		{"302 accepted", http.StatusFound, "", "/ok", 0, ""},
		{"302 login", http.StatusFound, "", "/login", apperr.KindAuth, "login page"},
		{"301 refused", http.StatusMovedPermanently, "", "/moved", apperr.KindNetwork, "check jenkinsUrl"},
		{"401", http.StatusUnauthorized, "", "", apperr.KindAuth, "Authentication failed"},
		{"403", http.StatusForbidden, "", "", apperr.KindAuth, "write access"},
		{"500 with short detail", http.StatusInternalServerError, "boom", "", apperr.KindNetwork, "(boom)"},
		{"500 with long detail hides it", http.StatusInternalServerError, strings.Repeat("x", 300), "", apperr.KindNetwork, "HTTP 500"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := extOps(t, func(w http.ResponseWriter, _ *http.Request) {
				if tc.location != "" {
					w.Header().Set("Location", tc.location)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			err := o.Client.PostJSON(extCtx, "p", []byte(`{"x":1}`))
			if tc.status == http.StatusFound && tc.kind == 0 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			extKind(t, err, tc.kind)
			if tc.contains != "" && !strings.Contains(err.Error(), tc.contains) {
				t.Fatalf("message %q does not contain %q", err.Error(), tc.contains)
			}
			if tc.status == http.StatusInternalServerError && tc.body == strings.Repeat("x", 300) && strings.Contains(err.Error(), "(xxx") {
				t.Fatalf("long detail should not be echoed: %v", err)
			}
		})
	}
}

func TestExtFetchCrumb(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /crumbIssuer/api/json": extJSON(`{"crumbRequestField":"Jenkins-Crumb","crumb":"abc123"}`),
		}))
		field, value, err := o.Client.FetchCrumb(extCtx)
		if err != nil {
			t.Fatal(err)
		}
		if field != "Jenkins-Crumb" || value != "abc123" {
			t.Fatalf("got %q %q", field, value)
		}
	})
	t.Run("invalid JSON is validation error", func(t *testing.T) {
		o := extOps(t, extJSON("{not json"))
		_, _, err := o.Client.FetchCrumb(extCtx)
		extKind(t, err, apperr.KindValidation)
	})
	t.Run("404 is passed through", func(t *testing.T) {
		o := extOps(t, extStatus(404))
		_, _, err := o.Client.FetchCrumb(extCtx)
		if !isStatus(err, 404) {
			t.Fatalf("want 404, got %v", err)
		}
	})
}

// --- error mapping across every endpoint ---

func TestExtNotFoundMapsTo404(t *testing.T) {
	for _, tc := range extNotFoundCases() {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call(extCtx, extOps(t, extStatus(http.StatusNotFound)))
			extKind(t, err, apperr.KindNotFound)
		})
	}
}

func TestExtServerErrorsAreMapped(t *testing.T) {
	for _, tc := range extAllCases() {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call(extCtx, extOps(t, extStatus(http.StatusInternalServerError)))
			e, ok := apperr.As(err)
			if !ok || e.Kind != apperr.KindNetwork || e.StatusCode != 500 {
				t.Fatalf("want network 500, got %v", err)
			}
		})
	}
}

func TestExtAuthStatusesAreMapped(t *testing.T) {
	for _, tc := range extAllCases() {
		for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
			t.Run(fmt.Sprintf("%s/%d", tc.name, code), func(t *testing.T) {
				err := tc.call(extCtx, extOps(t, extStatus(code)))
				extKind(t, err, apperr.KindAuth)
			})
		}
	}
}

func TestExtInvalidJSONIsValidationError(t *testing.T) {
	cases := []extCase{
		{"Jobs", func(ctx context.Context, o *Operations) error { return discard(o.Jobs(ctx, "")) }},
		{"JobDetail", func(ctx context.Context, o *Operations) error { return discard(o.JobDetail(ctx, extJob)) }},
		{"Queue", func(ctx context.Context, o *Operations) error { return discard(o.Queue(ctx)) }},
		{"QueueItem", func(ctx context.Context, o *Operations) error { return discard(o.QueueItem(ctx, 1)) }},
		{"BuildInfo", func(ctx context.Context, o *Operations) error { return discard(o.BuildInfo(ctx, extBuild)) }},
		{"TestReport", func(ctx context.Context, o *Operations) error { return discard(o.TestReport(ctx, extBuild)) }},
		{"WFAPIDescribe", func(ctx context.Context, o *Operations) error { return discard(o.WFAPIDescribe(ctx, extBuild)) }},
		{"PendingInputs", func(ctx context.Context, o *Operations) error { return discard(o.PendingInputs(ctx, extBuild)) }},
		{"WFAPINodeLog", func(ctx context.Context, o *Operations) error { return discard(o.WFAPINodeLog(ctx, extBuild, "3")) }},
		{"Agents", func(ctx context.Context, o *Operations) error { return discard(o.Agents(ctx)) }},
		{"AgentDetail", func(ctx context.Context, o *Operations) error { return discard(o.AgentDetail(ctx, "a")) }},
		{"LabelDetail", func(ctx context.Context, o *Operations) error { return discard(o.LabelDetail(ctx, "l")) }},
		{"Views", func(ctx context.Context, o *Operations) error { return discard(o.Views(ctx)) }},
		{"ViewDetail", func(ctx context.Context, o *Operations) error { return discard(o.ViewDetail(ctx, "v")) }},
		{"Plugins", func(ctx context.Context, o *Operations) error { return discard(o.Plugins(ctx)) }},
		{"ServerInfo", func(ctx context.Context, o *Operations) error { return discard(o.ServerInfo(ctx)) }},
		{"CurrentUser", func(ctx context.Context, o *Operations) error { return discard(o.CurrentUser(ctx)) }},
		{"UserDetail", func(ctx context.Context, o *Operations) error { return discard(o.UserDetail(ctx, "u")) }},
		{"People", func(ctx context.Context, o *Operations) error { return discard(o.People(ctx)) }},
		{"OverallLoad", func(ctx context.Context, o *Operations) error { return discard(o.OverallLoad(ctx)) }},
		{"Credentials", func(ctx context.Context, o *Operations) error { return discard(o.Credentials(ctx)) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call(extCtx, extOps(t, extJSON("{not json")))
			extKind(t, err, apperr.KindValidation)
		})
	}
}

func TestExtBadLocatorsAreUsageErrors(t *testing.T) {
	o := extOps(t, extStatus(500))
	const bad = "garbage"
	cases := []extCase{
		{"Jobs", func(ctx context.Context, o *Operations) error { return discard(o.Jobs(ctx, bad)) }},
		{"JobDetail", func(ctx context.Context, o *Operations) error { return discard(o.JobDetail(ctx, bad)) }},
		{"JobConfigXML", func(ctx context.Context, o *Operations) error { return discard(o.JobConfigXML(ctx, bad)) }},
		{"SetJobEnabled", func(ctx context.Context, o *Operations) error { return o.SetJobEnabled(ctx, bad, true) }},
		{"Trigger", func(ctx context.Context, o *Operations) error { return discard(o.Trigger(ctx, bad, nil)) }},
		{"BuildInfo", func(ctx context.Context, o *Operations) error { return discard(o.BuildInfo(ctx, bad)) }},
		{"SetBuildDescription", func(ctx context.Context, o *Operations) error { return o.SetBuildDescription(ctx, bad, "x") }},
		{"ToggleKeepLog", func(ctx context.Context, o *Operations) error { return o.ToggleKeepLog(ctx, bad) }},
		{"DownloadArtifact", func(ctx context.Context, o *Operations) error {
			return o.DownloadArtifact(ctx, bad, "a", io.Discard)
		}},
		{"StreamBuildConsole", func(ctx context.Context, o *Operations) error { return o.StreamBuildConsole(ctx, bad, io.Discard) }},
		{"ProgressiveConsole", func(ctx context.Context, o *Operations) error { return discard(o.ProgressiveConsole(ctx, bad, 0)) }},
		{"TestReport", func(ctx context.Context, o *Operations) error { return discard(o.TestReport(ctx, bad)) }},
		{"WFAPIDescribe", func(ctx context.Context, o *Operations) error { return discard(o.WFAPIDescribe(ctx, bad)) }},
		{"PendingInputs", func(ctx context.Context, o *Operations) error { return discard(o.PendingInputs(ctx, bad)) }},
		{"ProceedInput", func(ctx context.Context, o *Operations) error { return o.ProceedInput(ctx, bad, "ok") }},
		{"AbortInput", func(ctx context.Context, o *Operations) error { return o.AbortInput(ctx, bad, "ok") }},
		{"SubmitInput", func(ctx context.Context, o *Operations) error {
			return o.SubmitInput(ctx, bad, "ok", map[string]string{"a": "1"})
		}},
		{"WFAPINodeLog", func(ctx context.Context, o *Operations) error { return discard(o.WFAPINodeLog(ctx, bad, "3")) }},
		{"DeleteBuild", func(ctx context.Context, o *Operations) error { return o.DeleteBuild(ctx, bad) }},
		{"TermBuild", func(ctx context.Context, o *Operations) error { return o.TermBuild(ctx, bad) }},
		{"KillBuild", func(ctx context.Context, o *Operations) error { return o.KillBuild(ctx, bad) }},
		{"UpdateJobConfigXML", func(ctx context.Context, o *Operations) error { return o.UpdateJobConfigXML(ctx, bad, "<x/>") }},
		{"RenameJob", func(ctx context.Context, o *Operations) error { return o.RenameJob(ctx, bad, "n") }},
		{"DeleteJob", func(ctx context.Context, o *Operations) error { return o.DeleteJob(ctx, bad) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			extKind(t, tc.call(extCtx, o), apperr.KindUsage)
		})
	}
}

// --- api_extended.go ---

func TestExtClassicJobPath(t *testing.T) {
	cases := map[string]string{
		"pipelines/a/b":       "/job/a/job/b",
		"a/b":                 "/job/a/job/b",
		"/pipelines/a/":       "/job/a",
		"":                    "",
		"pipelines":           "",
		"pipelines/Team Apps": "/job/Team%20Apps",
		"pipelines/a/..":      "/job/a/job/%2E%2E",
	}
	for in, want := range cases {
		if got := ClassicJobPath(in); got != want {
			t.Errorf("ClassicJobPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExtClassicBuildPath(t *testing.T) {
	got := ClassicBuildPath(PipelineInfo{Path: "pipelines/a/b", BuildNumber: 42})
	if got != "/job/a/job/b/42" {
		t.Fatalf("got %q", got)
	}
}

func TestExtJobs(t *testing.T) {
	t.Run("root", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /api/json": func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasPrefix(r.URL.Query().Get("tree"), "jobs[") {
					t.Errorf("missing tree query: %q", r.URL.RawQuery)
				}
				_, _ = io.WriteString(w, `{"jobs":[{"name":"a","fullName":"Team/a","url":"u","_class":"hudson.model.FreeStyleProject"}]}`)
			},
		}))
		jobs, err := o.Jobs(extCtx, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(jobs) != 1 || jobs[0].Class != "hudson.model.FreeStyleProject" || jobs[0].FullName != "Team/a" {
			t.Fatalf("got %+v", jobs)
		}
	})
	t.Run("folder", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /job/Team/api/json": extJSON(`{"jobs":[]}`),
		}))
		jobs, err := o.Jobs(extCtx, "pipelines/Team")
		if err != nil || jobs == nil || len(jobs) != 0 {
			t.Fatalf("jobs=%v err=%v", jobs, err)
		}
	})
	t.Run("missing jobs key returns empty non-nil slice", func(t *testing.T) {
		o := extOps(t, extJSON(`{}`))
		jobs, err := o.Jobs(extCtx, "")
		if err != nil || jobs == nil {
			t.Fatalf("jobs=%v err=%v", jobs, err)
		}
	})
	t.Run("blank locator is root", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{"GET /api/json": extJSON(`{"jobs":[]}`)}))
		if _, err := o.Jobs(extCtx, "   "); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("404 message names folder", func(t *testing.T) {
		o := extOps(t, extStatus(404))
		_, err := o.Jobs(extCtx, "pipelines/Team")
		if err == nil || !strings.Contains(err.Error(), "Folder not found: pipelines/Team") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestExtJobDetail(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /job/Team/job/sample_job/api/json": extJSON(`{
			"name":"sample_job","fullName":"Team/sample_job","url":"u","description":"d",
			"buildable":true,"color":"blue","inQueue":false,"nextBuildNumber":9,
			"lastBuild":{"number":8,"url":"u8"},"lastSuccessfulBuild":null,
			"lastFailedBuild":{"number":7,"url":"u7"},
			"property":[
				{"parameterDefinitions":[
					{"name":"BRANCH","type":"StringParameterDefinition","description":"b","defaultParameterValue":{"value":"main"}},
					{"name":"ENV","type":"ChoiceParameterDefinition","choices":["dev","prod"]}
				]},
				{"parameterDefinitions":[]}
			]}`),
	}))
	d, err := o.JobDetail(extCtx, extJob)
	if err != nil {
		t.Fatal(err)
	}
	if d.NextBuildNumber != 9 || !d.Buildable || d.LastBuild == nil || d.LastBuild.Number != 8 {
		t.Fatalf("unexpected detail: %+v", d)
	}
	if d.LastSuccessfulBuild != nil || d.LastFailedBuild == nil || d.LastFailedBuild.Number != 7 {
		t.Fatalf("unexpected build refs: %+v", d)
	}
	if len(d.Parameters) != 2 {
		t.Fatalf("want 2 params, got %+v", d.Parameters)
	}
	if d.Parameters[0].Default != "main" || d.Parameters[1].Default != nil {
		t.Fatalf("defaults: %+v", d.Parameters)
	}
	if strings.Join(d.Parameters[1].Choices, ",") != "dev,prod" {
		t.Fatalf("choices: %+v", d.Parameters[1])
	}
}

func TestExtJobConfigXML(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /job/Team/job/sample_job/config.xml": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "<project/>")
		},
	}))
	got, err := o.JobConfigXML(extCtx, extJob)
	if err != nil || got != "<project/>" {
		t.Fatalf("got %q err=%v", got, err)
	}
}

func TestExtSetJobEnabled(t *testing.T) {
	var hits []string
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /job/Team/job/sample_job/enable":  func(w http.ResponseWriter, _ *http.Request) { hits = append(hits, "enable"); w.WriteHeader(200) },
		"POST /job/Team/job/sample_job/disable": func(w http.ResponseWriter, _ *http.Request) { hits = append(hits, "disable"); w.WriteHeader(200) },
	}))
	if err := o.SetJobEnabled(extCtx, extJob, true); err != nil {
		t.Fatal(err)
	}
	if err := o.SetJobEnabled(extCtx, extJob, false); err != nil {
		t.Fatal(err)
	}
	if strings.Join(hits, ",") != "enable,disable" {
		t.Fatalf("hits=%v", hits)
	}
}

func TestExtTriggerWithoutParams(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /job/Team/job/sample_job/build": extStatus(200),
	}))
	res, err := o.Trigger(extCtx, extJob, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Job != "pipelines/Team/sample_job" || res.QueueID != 0 {
		t.Fatalf("got %+v", res)
	}
}

func TestExtTriggerWithParamsParsesQueueID(t *testing.T) {
	var form url.Values
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /job/Team/job/sample_job/buildWithParameters": func(w http.ResponseWriter, r *http.Request) {
			form = extForm(r)
			w.Header().Set("Location", "http://jenkins.test/queue/item/77/")
			w.WriteHeader(http.StatusCreated)
		},
	}))
	res, err := o.Trigger(extCtx, extJob, map[string]string{"BRANCH": "main", "ENV": "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if res.QueueID != 77 || res.QueueURL != "http://jenkins.test/queue/item/77/" {
		t.Fatalf("got %+v", res)
	}
	if form.Get("BRANCH") != "main" || form.Get("ENV") != "dev" {
		t.Fatalf("form=%v", form)
	}
}

func TestExtQueue(t *testing.T) {
	t.Run("items", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /queue/api/json": extJSON(`{"items":[{"id":3,"blocked":true,"why":"waiting","task":{"name":"sample_job"},"executable":{"number":2,"url":"u"}}]}`),
		}))
		items, err := o.Queue(extCtx)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || items[0].ID != 3 || !items[0].Blocked || items[0].Task.Name != "sample_job" || items[0].Executable.Number != 2 {
			t.Fatalf("got %+v", items)
		}
	})
	t.Run("empty", func(t *testing.T) {
		o := extOps(t, extJSON(`{}`))
		items, err := o.Queue(extCtx)
		if err != nil || items == nil || len(items) != 0 {
			t.Fatalf("items=%v err=%v", items, err)
		}
	})
}

func TestExtQueueItem(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /queue/item/4/api/json": extJSON(`{"id":4,"buildable":true,"stuck":true}`),
	}))
	item, err := o.QueueItem(extCtx, 4)
	if err != nil {
		t.Fatal(err)
	}
	if item.ID != 4 || !item.Buildable || !item.Stuck {
		t.Fatalf("got %+v", item)
	}
	_, err = o.QueueItem(extCtx, 0)
	extKind(t, err, apperr.KindUsage)
	_, err = o.QueueItem(extCtx, -3)
	extKind(t, err, apperr.KindUsage)
}

func TestExtCancelQueueItem(t *testing.T) {
	var rawQuery string
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /queue/cancelItem": func(w http.ResponseWriter, r *http.Request) {
			rawQuery = r.URL.RawQuery
			w.WriteHeader(http.StatusFound)
		},
	}))
	if err := o.CancelQueueItem(extCtx, 5); err != nil {
		t.Fatal(err)
	}
	if rawQuery != "id=5" {
		t.Fatalf("query %q", rawQuery)
	}
	extKind(t, o.CancelQueueItem(extCtx, 0), apperr.KindUsage)
}

func TestExtWaitForQueueBuildPollsUntilFinished(t *testing.T) {
	var itemCalls, buildCalls atomic.Int32
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /queue/item/1/api/json": func(w http.ResponseWriter, _ *http.Request) {
			if itemCalls.Add(1) == 1 {
				_, _ = io.WriteString(w, `{"id":1}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":1,"executable":{"number":5,"url":"/job/sample_job/5/"}}`)
		},
		"GET /job/sample_job/5/api/json": func(w http.ResponseWriter, _ *http.Request) {
			switch buildCalls.Add(1) {
			case 1:
				_, _ = io.WriteString(w, `{"number":5,"building":true}`)
			case 2:
				_, _ = io.WriteString(w, `{"number":5,"building":false,"result":""}`)
			default:
				_, _ = io.WriteString(w, `{"number":5,"building":false,"result":"SUCCESS"}`)
			}
		},
	}))
	info, err := o.WaitForQueueBuild(extCtx, 1, true, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if info.Result != "SUCCESS" || info.Number != 5 {
		t.Fatalf("got %+v", info)
	}
	if buildCalls.Load() != 3 || itemCalls.Load() != 2 {
		t.Fatalf("calls: item=%d build=%d", itemCalls.Load(), buildCalls.Load())
	}
}

func TestExtWaitForQueueBuildReturnsWhenNotWaitingForCompletion(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /queue/item/1/api/json":     extJSON(`{"id":1,"executable":{"number":5,"url":"/job/sample_job/5/"}}`),
		"GET /job/sample_job/5/api/json": extJSON(`{"number":5,"building":true}`),
	}))
	info, err := o.WaitForQueueBuild(extCtx, 1, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Building {
		t.Fatalf("expected a still-running build, got %+v", info)
	}
}

func TestExtWaitForQueueBuildErrors(t *testing.T) {
	t.Run("cancelled queue item", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /queue/item/1/api/json": extJSON(`{"id":1,"cancelled":true}`),
		}))
		_, err := o.WaitForQueueBuild(extCtx, 1, true, time.Millisecond)
		if err == nil || !strings.Contains(err.Error(), "was cancelled") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("context deadline while queued", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /queue/item/1/api/json": extJSON(`{"id":1}`),
		}))
		ctx, cancel := context.WithTimeout(extCtx, 30*time.Millisecond)
		defer cancel()
		_, err := o.WaitForQueueBuild(ctx, 1, false, time.Millisecond)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("want deadline, got %v", err)
		}
	})
	t.Run("first build lookup fails without waiting", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /queue/item/1/api/json":     extJSON(`{"id":1,"executable":{"number":5,"url":"/job/sample_job/5/"}}`),
			"GET /job/sample_job/5/api/json": extStatus(500),
		}))
		_, err := o.WaitForQueueBuild(extCtx, 1, false, time.Millisecond)
		if !isStatus(err, 500) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("build lookup fails while waiting", func(t *testing.T) {
		var calls atomic.Int32
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /queue/item/1/api/json": extJSON(`{"id":1,"executable":{"number":5,"url":"/job/sample_job/5/"}}`),
			"GET /job/sample_job/5/api/json": func(w http.ResponseWriter, _ *http.Request) {
				if calls.Add(1) == 1 {
					_, _ = io.WriteString(w, `{"number":5,"building":true}`)
					return
				}
				w.WriteHeader(500)
			},
		}))
		_, err := o.WaitForQueueBuild(extCtx, 1, true, time.Millisecond)
		if !isStatus(err, 500) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestExtBuildInfo(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /job/Team/job/sample_job/5/api/json": extJSON(`{
			"number":5,"displayName":"#5","fullDisplayName":"sample_job #5","url":"u",
			"building":false,"result":"FAILURE","duration":1200,"estimatedDuration":1000,
			"timestamp":1700000000000,"description":"","keepLog":true,
			"artifacts":[{"fileName":"a.txt","relativePath":"out/a.txt"}],
			"actions":[
				{"causes":[{"shortDescription":"Started by user alice"},{"shortDescription":""}]},
				{"parameters":[{"name":"BRANCH","value":"main"}]},
				{}
			]}`),
	}))
	info, err := o.BuildInfo(extCtx, extBuild)
	if err != nil {
		t.Fatal(err)
	}
	if info.Result != "FAILURE" || !info.KeepLog || info.Number != 5 || len(info.Artifacts) != 1 {
		t.Fatalf("got %+v", info)
	}
	if len(info.Causes) != 1 || info.Causes[0] != "Started by user alice" {
		t.Fatalf("causes: %v", info.Causes)
	}
	if len(info.Parameters) != 1 || info.Parameters[0].Name != "BRANCH" {
		t.Fatalf("params: %+v", info.Parameters)
	}
}

func TestExtBuildInfoNotFoundMessage(t *testing.T) {
	o := extOps(t, extStatus(404))
	_, err := o.BuildInfo(extCtx, extBuild)
	if err == nil || !strings.Contains(err.Error(), "Build not found: pipelines/Team/sample_job/5") {
		t.Fatalf("got %v", err)
	}
}

func TestExtSetBuildDescriptionAndToggleKeepLog(t *testing.T) {
	var desc string
	var keepHits atomic.Int32
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /job/Team/job/sample_job/5/submitDescription": func(w http.ResponseWriter, r *http.Request) {
			desc = extForm(r).Get("description")
			w.WriteHeader(http.StatusFound)
		},
		"POST /job/Team/job/sample_job/5/toggleLogKeep": func(w http.ResponseWriter, _ *http.Request) {
			keepHits.Add(1)
			w.WriteHeader(http.StatusFound)
		},
	}))
	if err := o.SetBuildDescription(extCtx, extBuild, "deployed to staging"); err != nil {
		t.Fatal(err)
	}
	if desc != "deployed to staging" {
		t.Fatalf("description %q", desc)
	}
	if err := o.ToggleKeepLog(extCtx, extBuild); err != nil {
		t.Fatal(err)
	}
	if keepHits.Load() != 1 {
		t.Fatalf("toggle hits %d", keepHits.Load())
	}
}

func TestExtDownloadArtifactStreamsFile(t *testing.T) {
	var accept string
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /job/Team/job/sample_job/5/artifact/reports/my file.txt": func(w http.ResponseWriter, r *http.Request) {
			accept = r.Header.Get("Accept")
			_, _ = io.WriteString(w, "artifact body")
		},
	}))
	var buf strings.Builder
	if err := o.DownloadArtifact(extCtx, extBuild, "reports/my file.txt", &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "artifact body" || accept != "*/*" {
		t.Fatalf("body=%q accept=%q", buf.String(), accept)
	}
}

// Path segments that climb out of the artifact directory are cleaned to the
// artifact root and cannot reach another build or API endpoint.
func TestExtDownloadArtifactPathTraversal(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /job/Team/job/sample_job/5/artifact/a..b": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "valid-dots")
		},
	}))
	var buf strings.Builder
	if err := o.DownloadArtifact(extCtx, extBuild, "a..b", &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "valid-dots" {
		t.Fatalf("body %q", buf.String())
	}

	for _, bad := range []string{"", "   ", "/", "../..", "../../../etc/passwd"} {
		err := o.DownloadArtifact(extCtx, extBuild, bad, io.Discard)
		extKind(t, err, apperr.KindUsage)
	}
}

func TestExtDownloadArtifactWriterErrorPropagates(t *testing.T) {
	errDisk := errors.New("disk full")
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /job/Team/job/sample_job/5/artifact/a.txt": extJSON("data"),
	}))
	err := o.DownloadArtifact(extCtx, extBuild, "a.txt", writerFunc(func([]byte) (int, error) { return 0, errDisk }))
	if !errors.Is(err, errDisk) {
		t.Fatalf("want disk error, got %v", err)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestExtStreamBuildConsole(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /job/Team/job/sample_job/5/consoleText": func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Accept") != "text/plain" {
				t.Errorf("accept %q", r.Header.Get("Accept"))
			}
			_, _ = io.WriteString(w, "line1\nline2\n")
		},
	}))
	var buf strings.Builder
	if err := o.StreamBuildConsole(extCtx, extBuild, &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "line1\nline2\n" {
		t.Fatalf("got %q", buf.String())
	}
}

func TestExtProgressiveConsole(t *testing.T) {
	t.Run("uses X-Text-Size and X-More-Data", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /job/Team/job/sample_job/5/logText/progressiveText": func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("start") != "10" {
					t.Errorf("start query %q", r.URL.RawQuery)
				}
				w.Header().Set("X-Text-Size", "42")
				w.Header().Set("X-More-Data", "true")
				_, _ = io.WriteString(w, "chunk")
			},
		}))
		pt, err := o.ProgressiveConsole(extCtx, extBuild, 10)
		if err != nil {
			t.Fatal(err)
		}
		if pt.Text != "chunk" || pt.NextStart != 42 || !pt.MoreData {
			t.Fatalf("got %+v", pt)
		}
	})
	t.Run("falls back to start plus length", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /job/Team/job/sample_job/5/logText/progressiveText": func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("start") != "0" {
					t.Errorf("negative start should clamp to 0, got %q", r.URL.RawQuery)
				}
				w.Header().Set("X-Text-Size", "not-a-number")
				_, _ = io.WriteString(w, "abcd")
			},
		}))
		pt, err := o.ProgressiveConsole(extCtx, extBuild, -5)
		if err != nil {
			t.Fatal(err)
		}
		if pt.NextStart != 4 || pt.MoreData {
			t.Fatalf("got %+v", pt)
		}
	})
	t.Run("401 and 403 are auth errors", func(t *testing.T) {
		for _, code := range []int{401, 403} {
			o := extOps(t, extStatus(code))
			_, err := o.ProgressiveConsole(extCtx, extBuild, 0)
			extKind(t, err, apperr.KindAuth)
		}
	})
	t.Run("other failures are network errors", func(t *testing.T) {
		o := extOps(t, extStatus(500))
		_, err := o.ProgressiveConsole(extCtx, extBuild, 0)
		if !isStatus(err, 500) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestExtTestReport(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /job/Team/job/sample_job/5/testReport/api/json": extJSON(`{
			"failCount":1,"passCount":2,"skipCount":0,"duration":3.5,
			"suites":[{"name":"s","duration":1.0,"cases":[
				{"className":"c","name":"n","status":"FAILED","duration":0.1,"age":2,"errorDetails":"boom"}
			]}]}`),
	}))
	rep, err := o.TestReport(extCtx, extBuild)
	if err != nil {
		t.Fatal(err)
	}
	if rep.FailCount != 1 || rep.PassCount != 2 || len(rep.Suites) != 1 {
		t.Fatalf("got %+v", rep)
	}
	tc := rep.Suites[0].Cases[0]
	if tc.Status != "FAILED" || tc.ErrorDetails != "boom" || tc.Age != 2 {
		t.Fatalf("case %+v", tc)
	}
}

func TestExtTestReportMissingSuitesIsEmpty(t *testing.T) {
	o := extOps(t, extJSON(`{"failCount":0}`))
	rep, err := o.TestReport(extCtx, extBuild)
	if err != nil || rep.Suites == nil || len(rep.Suites) != 0 {
		t.Fatalf("rep=%+v err=%v", rep, err)
	}
}

func TestExtTestReportNotFoundMessage(t *testing.T) {
	o := extOps(t, extStatus(404))
	_, err := o.TestReport(extCtx, extBuild)
	extKind(t, err, apperr.KindNotFound)
	if !strings.Contains(err.Error(), "No test report found for build pipelines/Team/sample_job/5") {
		t.Fatalf("message %v", err)
	}
}

func TestExtWFAPIDescribe(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /job/Team/job/sample_job/5/wfapi/describe": extJSON(`{
			"id":"5","name":"#5","status":"SUCCESS","durationMillis":900,
			"stages":[{"id":"1","name":"Build","status":"SUCCESS","durationMillis":10,"pauseDurationMillis":2}]}`),
	}))
	run, err := o.WFAPIDescribe(extCtx, extBuild)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "SUCCESS" || len(run.Stages) != 1 || run.Stages[0].PauseDurationMillis != 2 {
		t.Fatalf("got %+v", run)
	}
}

func TestExtWFAPIDescribeMissingStagesIsEmpty(t *testing.T) {
	o := extOps(t, extJSON(`{"id":"5"}`))
	run, err := o.WFAPIDescribe(extCtx, extBuild)
	if err != nil || run.Stages == nil || len(run.Stages) != 0 {
		t.Fatalf("run=%+v err=%v", run, err)
	}
}

func TestExtPendingInputs(t *testing.T) {
	t.Run("list", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /job/Team/job/sample_job/5/wfapi/pendingInputActions": extJSON(
				`[{"id":"ok","message":"Deploy?","proceedUrl":"p","abortUrl":"a","submitter":"alice"}]`),
		}))
		in, err := o.PendingInputs(extCtx, extBuild)
		if err != nil {
			t.Fatal(err)
		}
		if len(in) != 1 || in[0].ID != "ok" || in[0].Submitter != "alice" {
			t.Fatalf("got %+v", in)
		}
	})
	t.Run("null is empty non-nil", func(t *testing.T) {
		o := extOps(t, extJSON(`null`))
		in, err := o.PendingInputs(extCtx, extBuild)
		if err != nil || in == nil || len(in) != 0 {
			t.Fatalf("in=%v err=%v", in, err)
		}
	})
}

func TestExtProceedAndAbortInput(t *testing.T) {
	var hits []string
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /job/Team/job/sample_job/5/input/ok/proceedEmpty": func(w http.ResponseWriter, _ *http.Request) {
			hits = append(hits, "proceed")
			w.WriteHeader(http.StatusFound)
		},
		"POST /job/Team/job/sample_job/5/input/a b/abort": func(w http.ResponseWriter, r *http.Request) {
			hits = append(hits, "abort:"+r.URL.Path)
			w.WriteHeader(http.StatusFound)
		},
	}))
	if err := o.ProceedInput(extCtx, extBuild, "ok"); err != nil {
		t.Fatal(err)
	}
	if err := o.AbortInput(extCtx, extBuild, "a b"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(hits, ",") != "proceed,abort:/job/Team/job/sample_job/5/input/a b/abort" {
		t.Fatalf("hits=%v", hits)
	}
	extKind(t, o.ProceedInput(extCtx, extBuild, "  "), apperr.KindUsage)
	extKind(t, o.AbortInput(extCtx, extBuild, ""), apperr.KindUsage)
}

func TestExtInputNotFoundMessage(t *testing.T) {
	o := extOps(t, extStatus(404))
	err := o.ProceedInput(extCtx, extBuild, "gone")
	extKind(t, err, apperr.KindNotFound)
	if !strings.Contains(err.Error(), `Input "gone" not found`) {
		t.Fatalf("message %v", err)
	}
}

func TestExtAgents(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /computer/api/json": extJSON(`{"computer":[
			{"displayName":"agent-1","offline":true,"temporarilyOffline":true,"offlineCauseReason":"maint",
			 "idle":false,"numExecutors":2,"assignedLabels":[{"name":"linux"},{"name":""}]},
			{"displayName":"master"}]}`),
	}))
	agents, err := o.Agents(extCtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 2 {
		t.Fatalf("got %+v", agents)
	}
	a := agents[0]
	if !a.TemporarilyOffline || a.OfflineCauseReason != "maint" || a.NumExecutors != 2 {
		t.Fatalf("agent %+v", a)
	}
	if len(a.Labels) != 1 || a.Labels[0] != "linux" {
		t.Fatalf("labels %v", a.Labels)
	}
}

func TestExtToggleAgentOffline(t *testing.T) {
	var msg string
	var gotPath string
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /computer/agent-1/toggleOffline": func(w http.ResponseWriter, r *http.Request) {
			msg = r.URL.Query().Get("offlineMessage")
			gotPath = r.URL.Path
			w.WriteHeader(http.StatusFound)
		},
		"POST /computer/agent-2/toggleOffline": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RawQuery != "" {
				t.Errorf("unexpected query %q", r.URL.RawQuery)
			}
			w.WriteHeader(http.StatusFound)
		},
	}))
	if err := o.ToggleAgentOffline(extCtx, "agent-1", "patching & upgrades"); err != nil {
		t.Fatal(err)
	}
	if msg != "patching & upgrades" || gotPath != "/computer/agent-1/toggleOffline" {
		t.Fatalf("msg=%q path=%q", msg, gotPath)
	}
	if err := o.ToggleAgentOffline(extCtx, "agent-2", ""); err != nil {
		t.Fatal(err)
	}
	extKind(t, o.ToggleAgentOffline(extCtx, " ", ""), apperr.KindUsage)
}

func TestExtViews(t *testing.T) {
	t.Run("list", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /api/json": extJSON(`{"views":[{"name":"All","url":"u","description":"d"}]}`),
		}))
		views, err := o.Views(extCtx)
		if err != nil || len(views) != 1 || views[0].Name != "All" {
			t.Fatalf("views=%+v err=%v", views, err)
		}
	})
	t.Run("missing key is empty", func(t *testing.T) {
		o := extOps(t, extJSON(`{}`))
		views, err := o.Views(extCtx)
		if err != nil || views == nil || len(views) != 0 {
			t.Fatalf("views=%v err=%v", views, err)
		}
	})
}

func TestExtPlugins(t *testing.T) {
	t.Run("list uses depth 1", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /pluginManager/api/json": func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("depth") != "1" {
					t.Errorf("query %q", r.URL.RawQuery)
				}
				_, _ = io.WriteString(w, `{"plugins":[{"shortName":"git","longName":"Git","version":"5.2","active":true,"enabled":true,"hasUpdate":true}]}`)
			},
		}))
		plugins, err := o.Plugins(extCtx)
		if err != nil || len(plugins) != 1 || !plugins[0].HasUpdate || plugins[0].ShortName != "git" {
			t.Fatalf("plugins=%+v err=%v", plugins, err)
		}
	})
	t.Run("missing key is empty", func(t *testing.T) {
		o := extOps(t, extJSON(`{}`))
		plugins, err := o.Plugins(extCtx)
		if err != nil || plugins == nil || len(plugins) != 0 {
			t.Fatalf("plugins=%v err=%v", plugins, err)
		}
	})
}

func TestExtServerInfo(t *testing.T) {
	o := extOps(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Jenkins", "2.440.1")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"mode":"NORMAL","nodeDescription":"master","numExecutors":2,"quietingDown":true,"useSecurity":true}`)
	})
	info, err := o.ServerInfo(extCtx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != "2.440.1" || info.Mode != "NORMAL" || !info.QuietingDown || !info.UseSecurity {
		t.Fatalf("got %+v", info)
	}
}

func TestExtRawAPIReturnsNon2xxWithoutError(t *testing.T) {
	var gotMethod, gotCT string
	var gotBody []byte
	o := extOps(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotCT = r.Method, r.Header.Get("Content-Type")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "nope")
	})
	raw, err := o.RawAPI(extCtx, "put", "/anything", "text/plain", []byte("payload"))
	if err != nil {
		t.Fatalf("RawAPI should not map statuses, got %v", err)
	}
	if raw.Status != 404 || string(raw.Body) != "nope" {
		t.Fatalf("raw %+v", raw)
	}
	if gotMethod != http.MethodPut || gotCT != "text/plain" || string(gotBody) != "payload" {
		t.Fatalf("method=%s ct=%q body=%q", gotMethod, gotCT, gotBody)
	}
}

// --- api_complete.go ---

func TestExtBuildLifecycleEndpoints(t *testing.T) {
	var hits []string
	record := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			hits = append(hits, name)
			w.WriteHeader(http.StatusFound)
		}
	}
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /job/Team/job/sample_job/5/doDelete": record("delete"),
		"POST /job/Team/job/sample_job/5/term":     record("term"),
		"POST /job/Team/job/sample_job/5/kill":     record("kill"),
	}))
	if err := o.DeleteBuild(extCtx, extBuild); err != nil {
		t.Fatal(err)
	}
	if err := o.TermBuild(extCtx, extBuild); err != nil {
		t.Fatal(err)
	}
	if err := o.KillBuild(extCtx, extBuild); err != nil {
		t.Fatal(err)
	}
	if strings.Join(hits, ",") != "delete,term,kill" {
		t.Fatalf("hits=%v", hits)
	}
}

func TestExtWFAPINodeLog(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /job/Team/job/sample_job/5/execution/node/3/wfapi/log": extJSON(
			`{"nodeId":"3","nodeStatus":"SUCCESS","length":4,"hasMore":false,"text":"done"}`),
	}))
	out, err := o.WFAPINodeLog(extCtx, extBuild, "3")
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "done" || out.NodeStatus != "SUCCESS" || out.Length != 4 {
		t.Fatalf("got %+v", out)
	}
	extKind(t, discard(o.WFAPINodeLog(extCtx, extBuild, " ")), apperr.KindUsage)
}

func TestExtSubmitInputDelegatesWithoutParams(t *testing.T) {
	var hit atomic.Int32
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /job/Team/job/sample_job/5/input/ok/proceedEmpty": func(w http.ResponseWriter, _ *http.Request) {
			hit.Add(1)
			w.WriteHeader(http.StatusFound)
		},
	}))
	if err := o.SubmitInput(extCtx, extBuild, "ok", nil); err != nil {
		t.Fatal(err)
	}
	if hit.Load() != 1 {
		t.Fatalf("proceedEmpty hits %d", hit.Load())
	}
	extKind(t, o.SubmitInput(extCtx, extBuild, " ", nil), apperr.KindUsage)
}

func TestExtSubmitInputSendsSortedParams(t *testing.T) {
	var form url.Values
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /job/Team/job/sample_job/5/input/ok/submit": func(w http.ResponseWriter, r *http.Request) {
			form = extForm(r)
			w.WriteHeader(http.StatusFound)
		},
	}))
	if err := o.SubmitInput(extCtx, extBuild, "ok", map[string]string{"b": "2", "a": "1"}); err != nil {
		t.Fatal(err)
	}
	if form.Get("proceed") != "Proceed" {
		t.Fatalf("form %v", form)
	}
	var payload struct {
		Parameter []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"parameter"`
	}
	if err := json.Unmarshal([]byte(form.Get("json")), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Parameter) != 2 || payload.Parameter[0].Name != "a" || payload.Parameter[1].Value != "2" {
		t.Fatalf("payload %+v", payload)
	}
	extKind(t, o.SubmitInput(extCtx, extBuild, " ", map[string]string{"a": "1"}), apperr.KindUsage)
	extKind(t, o.SubmitInput(extCtx, "garbage", "ok", map[string]string{"a": "1"}), apperr.KindUsage)
}

func TestExtCreateJob(t *testing.T) {
	var gotName, gotCT, gotBody string
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /createItem": func(w http.ResponseWriter, r *http.Request) {
			gotName = r.URL.Query().Get("name")
			gotCT = r.Header.Get("Content-Type")
			b, _ := io.ReadAll(r.Body)
			gotBody = string(b)
			w.WriteHeader(http.StatusOK)
		},
		"POST /job/Team/createItem": extStatus(http.StatusOK),
	}))
	if err := o.CreateJob(extCtx, "", "my job", "<project/>"); err != nil {
		t.Fatal(err)
	}
	if gotName != "my job" || gotCT != "application/xml" || gotBody != "<project/>" {
		t.Fatalf("name=%q ct=%q body=%q", gotName, gotCT, gotBody)
	}
	if err := o.CreateJob(extCtx, "pipelines/Team", "child", "<x/>"); err != nil {
		t.Fatal(err)
	}
	extKind(t, o.CreateJob(extCtx, "", "  ", "<x/>"), apperr.KindUsage)
	extKind(t, o.CreateJob(extCtx, "", "job", " "), apperr.KindUsage)
	extKind(t, o.CreateJob(extCtx, "garbage", "job", "<x/>"), apperr.KindUsage)
}

func TestExtCopyJob(t *testing.T) {
	var query url.Values
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /createItem": func(w http.ResponseWriter, r *http.Request) {
			query = r.URL.Query()
			w.WriteHeader(http.StatusFound)
		},
		"POST /job/Team/createItem": extStatus(http.StatusFound),
	}))
	if err := o.CopyJob(extCtx, "", "new job", "old job"); err != nil {
		t.Fatal(err)
	}
	if query.Get("name") != "new job" || query.Get("mode") != "copy" || query.Get("from") != "old job" {
		t.Fatalf("query %v", query)
	}
	if err := o.CopyJob(extCtx, "pipelines/Team", "n", "o"); err != nil {
		t.Fatal(err)
	}
	extKind(t, o.CopyJob(extCtx, "", "", "o"), apperr.KindUsage)
	extKind(t, o.CopyJob(extCtx, "", "n", " "), apperr.KindUsage)
	extKind(t, o.CopyJob(extCtx, "garbage", "n", "o"), apperr.KindUsage)
}

func TestExtUpdateJobConfigXML(t *testing.T) {
	var gotBody, gotCT string
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /job/Team/job/sample_job/config.xml": func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			gotBody, gotCT = string(b), r.Header.Get("Content-Type")
			w.WriteHeader(http.StatusOK)
		},
	}))
	if err := o.UpdateJobConfigXML(extCtx, extJob, "<project/>"); err != nil {
		t.Fatal(err)
	}
	if gotBody != "<project/>" || gotCT != "application/xml" {
		t.Fatalf("body=%q ct=%q", gotBody, gotCT)
	}
	extKind(t, o.UpdateJobConfigXML(extCtx, extJob, " \n"), apperr.KindUsage)
}

func TestExtRenameAndDeleteJob(t *testing.T) {
	var newName string
	var deleted atomic.Int32
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /job/Team/job/sample_job/confirmRename": func(w http.ResponseWriter, r *http.Request) {
			newName = r.URL.Query().Get("newName")
			w.WriteHeader(http.StatusFound)
		},
		"POST /job/Team/job/sample_job/doDelete": func(w http.ResponseWriter, _ *http.Request) {
			deleted.Add(1)
			w.WriteHeader(http.StatusFound)
		},
	}))
	if err := o.RenameJob(extCtx, extJob, "  renamed job "); err != nil {
		t.Fatal(err)
	}
	if newName != "renamed job" {
		t.Fatalf("newName %q", newName)
	}
	if err := o.DeleteJob(extCtx, extJob); err != nil {
		t.Fatal(err)
	}
	if deleted.Load() != 1 {
		t.Fatalf("delete hits %d", deleted.Load())
	}
	extKind(t, o.RenameJob(extCtx, extJob, "  "), apperr.KindUsage)
}

func TestExtComputerSegment(t *testing.T) {
	cases := map[string]string{
		"Built-In Node": "(built-in)",
		"built-in node": "(built-in)",
		"master":        "(built-in)",
		"built-in":      "(built-in)",
		"  agent-1 ":    "agent-1",
		"a b":           "a%20b",
	}
	for in, want := range cases {
		if got := computerSegment(in); got != want {
			t.Errorf("computerSegment(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExtAgentDetailAndConfig(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /computer/(built-in)/api/json": extJSON(
			`{"displayName":"master","numExecutors":2,"assignedLabels":[{"name":"linux"},{"name":""}]}`),
		"GET /computer/agent-1/config.xml": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "<slave/>")
		},
	}))
	a, err := o.AgentDetail(extCtx, "master")
	if err != nil {
		t.Fatal(err)
	}
	if a.DisplayName != "master" || len(a.Labels) != 1 || a.Labels[0] != "linux" {
		t.Fatalf("agent %+v", a)
	}
	xml, err := o.AgentConfigXML(extCtx, "agent-1")
	if err != nil || xml != "<slave/>" {
		t.Fatalf("xml=%q err=%v", xml, err)
	}
	extKind(t, discard(o.AgentDetail(extCtx, "")), apperr.KindUsage)
	_, err = o.AgentConfigXML(extCtx, " ")
	extKind(t, err, apperr.KindUsage)
}

func TestExtLaunchAndDeleteAgent(t *testing.T) {
	var hits []string
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /computer/agent-1/launchSlaveAgent": func(w http.ResponseWriter, _ *http.Request) {
			hits = append(hits, "launch")
			w.WriteHeader(http.StatusFound)
		},
		"POST /computer/agent-1/doDelete": func(w http.ResponseWriter, _ *http.Request) {
			hits = append(hits, "delete")
			w.WriteHeader(http.StatusFound)
		},
	}))
	if err := o.LaunchAgent(extCtx, "agent-1"); err != nil {
		t.Fatal(err)
	}
	if err := o.DeleteAgent(extCtx, "agent-1"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(hits, ",") != "launch,delete" {
		t.Fatalf("hits=%v", hits)
	}
	extKind(t, o.LaunchAgent(extCtx, ""), apperr.KindUsage)
	extKind(t, o.DeleteAgent(extCtx, " "), apperr.KindUsage)
}

func TestExtLabelDetail(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /label/linux/api/json": extJSON(`{
			"name":"linux","totalExecutors":4,"busyExecutors":1,"idleExecutors":3,"offline":false,
			"nodes":[{"nodeName":""},{"nodeName":"agent-1"}],
			"tiedJobs":[{"name":"sample_job","url":"u"}]}`),
	}))
	l, err := o.LabelDetail(extCtx, " linux ")
	if err != nil {
		t.Fatal(err)
	}
	if l.TotalExecutors != 4 || strings.Join(l.Nodes, ",") != "Built-In Node,agent-1" || len(l.TiedJobs) != 1 {
		t.Fatalf("label %+v", l)
	}
	extKind(t, discard(o.LabelDetail(extCtx, "  ")), apperr.KindUsage)
}

func TestExtViewDetail(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /view/My View/api/json": extJSON(`{"name":"My View","url":"u","jobs":[{"name":"a"}]}`),
		"GET /view/Empty/api/json":   extJSON(`{"name":"Empty"}`),
	}))
	v, err := o.ViewDetail(extCtx, "My View")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Jobs) != 1 || v.Jobs[0].Name != "a" {
		t.Fatalf("view %+v", v)
	}
	e, err := o.ViewDetail(extCtx, "Empty")
	if err != nil || e.Jobs == nil || len(e.Jobs) != 0 {
		t.Fatalf("empty view %+v err=%v", e, err)
	}
	extKind(t, discard(o.ViewDetail(extCtx, " ")), apperr.KindUsage)
}

func TestExtViewWrites(t *testing.T) {
	var created url.Values
	var added, removed, deleted atomic.Int32
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /createView": func(w http.ResponseWriter, r *http.Request) {
			created = extForm(r)
			w.WriteHeader(http.StatusFound)
		},
		"POST /view/All/addJobToView": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("name") != "job one" {
				t.Errorf("add query %q", r.URL.RawQuery)
			}
			added.Add(1)
			w.WriteHeader(http.StatusFound)
		},
		"POST /view/All/removeJobFromView": func(w http.ResponseWriter, _ *http.Request) {
			removed.Add(1)
			w.WriteHeader(http.StatusFound)
		},
		"POST /view/All/doDelete": func(w http.ResponseWriter, _ *http.Request) {
			deleted.Add(1)
			w.WriteHeader(http.StatusFound)
		},
	}))
	if err := o.CreateView(extCtx, "Mine"); err != nil {
		t.Fatal(err)
	}
	if created.Get("name") != "Mine" || created.Get("mode") != "hudson.model.ListView" || !strings.Contains(created.Get("json"), "ListView") {
		t.Fatalf("create form %v", created)
	}
	if err := o.AddJobToView(extCtx, "All", "job one"); err != nil {
		t.Fatal(err)
	}
	if err := o.RemoveJobFromView(extCtx, "All", "job"); err != nil {
		t.Fatal(err)
	}
	if err := o.DeleteView(extCtx, "All"); err != nil {
		t.Fatal(err)
	}
	if added.Load() != 1 || removed.Load() != 1 || deleted.Load() != 1 {
		t.Fatalf("added=%d removed=%d deleted=%d", added.Load(), removed.Load(), deleted.Load())
	}
	extKind(t, o.CreateView(extCtx, " "), apperr.KindUsage)
	extKind(t, o.AddJobToView(extCtx, "All", " "), apperr.KindUsage)
	extKind(t, o.RemoveJobFromView(extCtx, " ", "job"), apperr.KindUsage)
	extKind(t, o.DeleteView(extCtx, ""), apperr.KindUsage)
}

func TestExtCurrentUserAndDetail(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /me/api/json":         extJSON(`{"id":"me","fullName":"Me Person","absoluteUrl":"u"}`),
		"GET /user/alice/api/json": extJSON(`{"id":"alice","fullName":"Alice A","description":"d"}`),
	}))
	me, err := o.CurrentUser(extCtx)
	if err != nil || me.ID != "me" {
		t.Fatalf("me=%+v err=%v", me, err)
	}
	u, err := o.UserDetail(extCtx, " alice ")
	if err != nil || u.FullName != "Alice A" || u.Description != "d" {
		t.Fatalf("user=%+v err=%v", u, err)
	}
	extKind(t, discard(o.UserDetail(extCtx, "")), apperr.KindUsage)
}

func TestExtPeopleUsesAsynchPeople(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /asynchPeople/api/json": extJSON(`{"users":[
			{"user":{"id":"alice","fullName":"Alice"}},
			{"user":{}}
		]}`),
	}))
	people, err := o.People(extCtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 1 || people[0].ID != "alice" {
		t.Fatalf("people %+v", people)
	}
}

func TestExtPeopleFallsBackToPeopleEndpoint(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /asynchPeople/api/json": extStatus(404),
		"GET /people/api/json":       extJSON(`{"users":[{"user":{"id":"bob","fullName":"Bob"}}]}`),
	}))
	people, err := o.People(extCtx)
	if err != nil || len(people) != 1 || people[0].ID != "bob" {
		t.Fatalf("people=%+v err=%v", people, err)
	}
}

func TestExtPeopleFallsBackToCurrentUser(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /asynchPeople/api/json": extStatus(404),
		"GET /people/api/json":       extStatus(404),
		"GET /me/api/json":           extJSON(`{"id":"me","fullName":"Me"}`),
	}))
	people, err := o.People(extCtx)
	if err != nil || len(people) != 1 || people[0].ID != "me" {
		t.Fatalf("people=%+v err=%v", people, err)
	}
}

func TestExtPeopleReturnsOriginal404WhenEverythingIsMissing(t *testing.T) {
	o := extOps(t, extStatus(404))
	_, err := o.People(extCtx)
	if !isStatus(err, 404) {
		t.Fatalf("want original 404, got %v", err)
	}
}

func TestExtPeopleDoesNotFallBackOnOtherErrors(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /asynchPeople/api/json": extStatus(500),
	}))
	_, err := o.People(extCtx)
	if !isStatus(err, 500) {
		t.Fatalf("want 500 without fallback, got %v", err)
	}
}

func TestExtOverallLoad(t *testing.T) {
	o := extOps(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/overallLoad/api/json" || r.URL.Query().Get("depth") != "1" {
			t.Errorf("unexpected %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `{"busyExecutors":{"min":1.5},"queueLength":{"min":0}}`)
	})
	load, err := o.OverallLoad(extCtx)
	if err != nil {
		t.Fatal(err)
	}
	if load.BusyExecutors == nil || load.QueueLength == nil || load.TotalExecutors != nil {
		t.Fatalf("load %+v", load)
	}
}

func TestExtQuietDownAndRestart(t *testing.T) {
	var reason string
	var hasReason bool
	var cancelled, restarted atomic.Int32
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /quietDown": func(w http.ResponseWriter, r *http.Request) {
			reason = r.URL.Query().Get("reason")
			hasReason = r.URL.Query().Has("reason")
			w.WriteHeader(http.StatusFound)
		},
		"POST /cancelQuietDown": func(w http.ResponseWriter, _ *http.Request) {
			cancelled.Add(1)
			w.WriteHeader(http.StatusFound)
		},
		"POST /safeRestart": func(w http.ResponseWriter, _ *http.Request) {
			restarted.Add(1)
			w.WriteHeader(http.StatusFound)
		},
	}))
	if err := o.QuietDown(extCtx, "patch window"); err != nil {
		t.Fatal(err)
	}
	if reason != "patch window" {
		t.Fatalf("reason %q", reason)
	}
	if err := o.QuietDown(extCtx, "   "); err != nil {
		t.Fatal(err)
	}
	if hasReason {
		t.Fatal("blank reason should not be sent")
	}
	if err := o.CancelQuietDown(extCtx); err != nil {
		t.Fatal(err)
	}
	if err := o.SafeRestart(extCtx); err != nil {
		t.Fatal(err)
	}
	if cancelled.Load() != 1 || restarted.Load() != 1 {
		t.Fatalf("cancelled=%d restarted=%d", cancelled.Load(), restarted.Load())
	}
}

func TestExtInstallPlugin(t *testing.T) {
	var body, ct string
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /pluginManager/installNecessaryPlugins": func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			body, ct = string(b), r.Header.Get("Content-Type")
			w.WriteHeader(http.StatusOK)
		},
	}))
	if err := o.InstallPlugin(extCtx, " git ", "2.0"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, `<install plugin="git@2.0" />`) || ct != "application/xml" {
		t.Fatalf("body=%q ct=%q", body, ct)
	}
	if err := o.InstallPlugin(extCtx, "git", " "); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, `plugin="git@latest"`) {
		t.Fatalf("blank version should default to latest: %q", body)
	}
	extKind(t, o.InstallPlugin(extCtx, " ", "1"), apperr.KindUsage)
}

func TestExtCredentials(t *testing.T) {
	t.Run("list", func(t *testing.T) {
		o := extOps(t, extMux(t, map[string]http.HandlerFunc{
			"GET /credentials/store/system/domain/_/api/json": extJSON(
				`{"credentials":[{"id":"c1","displayName":"deploy","typeName":"UsernamePassword"}]}`),
		}))
		creds, err := o.Credentials(extCtx)
		if err != nil || len(creds) != 1 || creds[0].ID != "c1" || creds[0].TypeName != "UsernamePassword" {
			t.Fatalf("creds=%+v err=%v", creds, err)
		}
	})
	t.Run("missing key is empty", func(t *testing.T) {
		o := extOps(t, extJSON(`{}`))
		creds, err := o.Credentials(extCtx)
		if err != nil || creds == nil || len(creds) != 0 {
			t.Fatalf("creds=%v err=%v", creds, err)
		}
	})
	t.Run("plugin missing explains itself", func(t *testing.T) {
		o := extOps(t, extStatus(404))
		_, err := o.Credentials(extCtx)
		extKind(t, err, apperr.KindNotFound)
		if !strings.Contains(err.Error(), "Credentials plugin API not available") {
			t.Fatalf("message %v", err)
		}
	})
}

func TestExtNullListsBecomeEmptyArrays(t *testing.T) {
	o := extOps(t, extJSON(`{"jobs":null,"items":null}`))
	jobs, err := o.Jobs(extCtx, "")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(jobs)
	if string(b) != "[]" {
		t.Fatalf("want [] for null jobs, got %s", b)
	}
	items, err := o.Queue(extCtx)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = json.Marshal(items)
	if string(b) != "[]" {
		t.Fatalf("want [] for null queue items, got %s", b)
	}
}

func TestExtPostWithBodyDirect(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"POST /ok":    extFound("/done"),
		"POST /plain": extStatus(http.StatusNoContent),
		"POST /login": extFound("/login?from=x"),
		"POST /moved": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "/x")
			w.WriteHeader(http.StatusMovedPermanently)
		},
		"POST /detail": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "bad field")
		},
	}))
	raw, err := o.Client.postWithBody(extCtx, "/ok", "application/xml", []byte("<x/>"))
	if err != nil || raw.Status != http.StatusFound || raw.Location != "/done" {
		t.Fatalf("raw=%+v err=%v", raw, err)
	}
	if _, err := o.Client.postWithBody(extCtx, "/plain", "application/xml", nil); err != nil {
		t.Fatalf("204 should be accepted: %v", err)
	}
	_, err = o.Client.postWithBody(extCtx, "/login", "application/xml", nil)
	extKind(t, err, apperr.KindAuth)
	_, err = o.Client.postWithBody(extCtx, "/moved", "application/xml", nil)
	extKind(t, err, apperr.KindNetwork)
	_, err = o.Client.postWithBody(extCtx, "/detail", "application/xml", nil)
	if err == nil || !strings.Contains(err.Error(), "(bad field)") {
		t.Fatalf("want detail in message, got %v", err)
	}
}
