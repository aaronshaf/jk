package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/jenkins"
	"github.com/aaronshaf/jk/internal/output"
	"github.com/aaronshaf/jk/internal/platform"
)

const blue = "/blue/rest/organizations/jenkins/"

type run struct {
	id     int
	result string
}

// fakeJenkins serves Blue Ocean runs and nodes from in-memory state.
type fakeJenkins struct {
	mu       sync.Mutex
	runs     map[string][]run    // job path -> runs, newest first
	failNode map[string][]string // "job path/id" -> failed node names
	console  map[string]string   // "job path/id/node" -> log
	links    map[string]string   // "job path/id" -> sub build href
	down     map[string]bool     // job path -> serve 500
	code     map[string]int      // job path -> serve this status
	requests []string
}

func newFake() *fakeJenkins {
	return &fakeJenkins{
		runs: map[string][]run{}, failNode: map[string][]string{},
		console: map[string]string{}, links: map[string]string{}, down: map[string]bool{}, code: map[string]int{},
	}
}

func (f *fakeJenkins) setRuns(job string, runs ...run) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs[job] = runs
}

func (f *fakeJenkins) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.URL.Path)
	rest := strings.TrimPrefix(r.URL.Path, blue)
	switch {
	case strings.HasSuffix(rest, "/runs/"):
		job := strings.TrimSuffix(rest, "/runs/")
		if f.down[job] {
			http.Error(w, "boom", 500)
			return
		}
		if c := f.code[job]; c != 0 {
			http.Error(w, "status", c)
			return
		}
		var out []map[string]any
		for i, x := range f.runs[job] {
			start := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC).Add(time.Duration(x.id) * time.Minute)
			out = append(out, map[string]any{
				"id": strconv.Itoa(x.id), "result": x.result, "state": runState(x.result),
				"startTime": start.Format("2006-01-02T15:04:05.000-0700"),
				"_links":    map[string]any{"self": map[string]string{"href": fmt.Sprintf("/x/%d/%d", i, x.id)}},
				"changeSet": []map[string]string{{"commitId": "abcdef123", "msg": "fix thing\nbody"}},
			})
		}
		_ = json.NewEncoder(w).Encode(out)
	case strings.Contains(rest, "/runs/") && strings.HasSuffix(rest, "/nodes/"):
		job, id, _ := strings.Cut(strings.TrimSuffix(rest, "/nodes/"), "/runs/")
		nodes := []map[string]any{{"id": "1", "displayName": "Checkout", "result": "SUCCESS", "state": "FINISHED"}}
		for i, name := range f.failNode[job+"/"+id] {
			n := map[string]any{"id": strconv.Itoa(10 + i), "displayName": name, "result": "FAILURE", "state": "FINISHED"}
			if i == 0 {
				if href := f.links[job+"/"+id]; href != "" {
					n["actions"] = []map[string]any{{"link": map[string]string{"href": href}}}
				}
			}
			nodes = append(nodes, n)
		}
		_ = json.NewEncoder(w).Encode(nodes)
	case strings.Contains(rest, "/nodes/") && strings.HasSuffix(rest, "/log/"):
		_, _ = w.Write([]byte(f.console[strings.TrimSuffix(rest, "/log/")]))
	default:
		http.NotFound(w, r)
	}
}

type fakeNotifier struct {
	mu   sync.Mutex
	got  []platform.Notification
	sent chan struct{}
}

func (n *fakeNotifier) Notify(_ context.Context, x platform.Notification) {
	n.mu.Lock()
	n.got = append(n.got, x)
	n.mu.Unlock()
	if n.sent != nil {
		n.sent <- struct{}{}
	}
}

func (n *fakeNotifier) subjects() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var s []string
	for _, x := range n.got {
		s = append(s, x.Subtitle)
	}
	return s
}

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	tickers map[time.Duration]*fakeTicker
	created chan time.Duration
}

type fakeTicker struct {
	ch chan time.Time
}

func (t *fakeTicker) C() <-chan time.Time { return t.ch }
func (t *fakeTicker) Stop()               {}

func newClock() *fakeClock {
	return &fakeClock{
		now:     time.Date(2024, 1, 1, 13, 0, 0, 0, time.UTC),
		tickers: map[time.Duration]*fakeTicker{},
		created: make(chan time.Duration, 8),
	}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) NewTicker(d time.Duration) Ticker {
	t := &fakeTicker{ch: make(chan time.Time, 1)}
	c.mu.Lock()
	c.tickers[d] = t
	c.mu.Unlock()
	c.created <- d
	return t
}

func (c *fakeClock) fire(d time.Duration) {
	c.mu.Lock()
	t := c.tickers[d]
	c.mu.Unlock()
	t.ch <- c.Now()
}

func setup(t *testing.T, opts Options) (*Watcher, *fakeJenkins, *fakeNotifier, *fakeClock) {
	t.Helper()
	fj := newFake()
	srv := httptest.NewServer(fj)
	t.Cleanup(srv.Close)
	client := jenkins.NewClientWith(srv.URL, "Basic x", nil)
	n := &fakeNotifier{}
	c := newClock()
	if opts.Interval == 0 {
		opts.Interval = 30 * time.Second
	}
	if opts.Limit == 0 {
		opts.Limit = 20
	}
	opts.Notify = true
	w := New(OpsSource{Ops: &jenkins.Operations{Client: client}}, n, c, opts)
	return w, fj, n, c
}

func ids(fs []Failure) []string {
	var s []string
	for _, f := range fs {
		s = append(s, f.Build.ID)
	}
	return s
}

func eq(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }

func TestHighWaterMark(t *testing.T) {
	ctx := context.Background()
	w, fj, n, _ := setup(t, Options{})
	job := "pipelines/Canvas/main"
	fj.setRuns(job, run{3, "FAILURE"}, run{2, "SUCCESS"}, run{1, "FAILURE"})
	if _, err := w.Init(ctx, []string{"pipelines/Canvas/main"}); err != nil {
		t.Fatal(err)
	}
	if got := n.subjects(); len(got) != 0 {
		t.Fatalf("init notified: %v", got)
	}
	if got := ids(w.Snapshot().Failures); !eq(got, []string{"1", "3"}) {
		t.Fatalf("initial failures = %v", got)
	}
	if hw := w.Snapshot().Pipelines[0].HighWater; hw != 3 {
		t.Fatalf("high water = %d", hw)
	}

	steps := []struct {
		name   string
		runs   []run
		alerts []string
	}{
		{"nothing new", []run{{3, "FAILURE"}, {2, "SUCCESS"}, {1, "FAILURE"}}, nil},
		{"new failure alerts", []run{{4, "FAILURE"}, {3, "FAILURE"}}, []string{"Canvas/main #4"}},
		{"no duplicate", []run{{4, "FAILURE"}, {3, "FAILURE"}}, nil},
		{"success ignored", []run{{5, "SUCCESS"}, {4, "FAILURE"}}, nil},
		{"unstable and aborted ignored", []run{{7, "ABORTED"}, {6, "UNSTABLE"}, {5, "SUCCESS"}}, nil},
		{"later failure alerts", []run{{8, "FAILURE"}, {7, "ABORTED"}}, []string{"Canvas/main #8"}},
	}
	for _, s := range steps {
		fj.setRuns(job, s.runs...)
		alerts, err := w.Poll(ctx)
		if err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		var got []string
		for _, a := range alerts {
			got = append(got, a.Pipeline+" #"+a.Build.ID)
		}
		if !eq(got, s.alerts) {
			t.Fatalf("%s: alerts = %v, want %v", s.name, got, s.alerts)
		}
	}
	if got := n.subjects(); !eq(got, []string{"Canvas/main #4", "Canvas/main #8"}) {
		t.Fatalf("notifications = %v", got)
	}
	snap := w.Snapshot()
	if snap.Selected != len(snap.Failures)-1 {
		t.Fatalf("selection = %d of %d", snap.Selected, len(snap.Failures))
	}
}

func TestNotificationContent(t *testing.T) {
	ctx := context.Background()
	w, fj, n, _ := setup(t, Options{})
	job := "pipelines/Canvas/main"
	fj.setRuns(job, run{1, "SUCCESS"})
	if _, err := w.Init(ctx, []string{job}); err != nil {
		t.Fatal(err)
	}
	fj.setRuns(job, run{2, "FAILURE"}, run{1, "SUCCESS"})
	fj.failNode[job+"/2"] = []string{"Lint", "Tests"}
	if _, err := w.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	got := n.got[0]
	want := platform.Notification{Title: "Jenkins Build Failed", Subtitle: "Canvas/main #2", Body: "\"fix thing\"\n2 failed stages", Sound: true}
	if got != want {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestNoNotifyOption(t *testing.T) {
	ctx := context.Background()
	w, fj, n, _ := setup(t, Options{})
	w.opts.Notify = false
	job := "pipelines/Canvas/main"
	fj.setRuns(job, run{1, "SUCCESS"})
	_, _ = w.Init(ctx, []string{job})
	fj.setRuns(job, run{2, "FAILURE"}, run{1, "SUCCESS"})
	alerts, _ := w.Poll(ctx)
	if len(alerts) != 1 || len(n.got) != 0 {
		t.Fatalf("alerts=%d notified=%d", len(alerts), len(n.got))
	}
}

func TestPerPipelineIsolation(t *testing.T) {
	ctx := context.Background()
	w, fj, n, _ := setup(t, Options{})
	a, b := "pipelines/A/main", "pipelines/B/main"
	fj.setRuns(a, run{10, "SUCCESS"})
	fj.setRuns(b, run{200, "SUCCESS"})
	if _, err := w.Init(ctx, []string{a, b}); err != nil {
		t.Fatal(err)
	}
	// A #11 is below B's high water mark but must still alert for A.
	fj.setRuns(a, run{11, "FAILURE"}, run{10, "SUCCESS"})
	if _, err := w.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	fj.setRuns(b, run{201, "FAILURE"}, run{200, "SUCCESS"})
	if _, err := w.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	if got := n.subjects(); !eq(got, []string{"A/main #11", "B/main #201"}) {
		t.Fatalf("notifications = %v", got)
	}
	hw := w.Snapshot().Pipelines
	if hw[0].HighWater != 11 || hw[1].HighWater != 201 {
		t.Fatalf("high water = %+v", hw)
	}
}

func TestFailureListBounded(t *testing.T) {
	ctx := context.Background()
	w, fj, _, _ := setup(t, Options{})
	job := "pipelines/Canvas/main"
	var runs []run
	for i := 15; i >= 1; i-- {
		runs = append(runs, run{i, "FAILURE"})
	}
	fj.setRuns(job, runs...)
	if _, err := w.Init(ctx, []string{job}); err != nil {
		t.Fatal(err)
	}
	snap := w.Snapshot()
	if len(snap.Failures) != MaxRecentFailures || snap.Failures[0].Build.ID != "6" || snap.Selected != 9 {
		t.Fatalf("ids=%v selected=%d", ids(snap.Failures), snap.Selected)
	}
	fj.setRuns(job, append([]run{{18, "FAILURE"}, {17, "FAILURE"}, {16, "FAILURE"}}, runs...)...)
	if _, err := w.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	snap = w.Snapshot()
	want := []string{"9", "10", "11", "12", "13", "14", "15", "16", "17", "18"}
	if !eq(ids(snap.Failures), want) || snap.Selected != 9 {
		t.Fatalf("ids=%v selected=%d", ids(snap.Failures), snap.Selected)
	}
}

func TestFailedNodesForPathWithSpaces(t *testing.T) {
	ctx := context.Background()
	w, fj, _, _ := setup(t, Options{})
	job := "pipelines/App Fundamentals/sentry-inst_jobs"
	fj.setRuns(job, run{7, "FAILURE"})
	fj.failNode[job+"/7"] = []string{"Run Tests"}
	for _, locator := range []string{job, "https://ci.example.com/job/App%20Fundamentals/job/sentry-inst_jobs/", "https://ci.example.com/blue/organizations/jenkins/pipelines/App%20Fundamentals/sentry-inst_jobs/"} {
		w2 := New(w.src, nil, w.clock, w.opts)
		if _, err := w2.Init(ctx, []string{locator}); err != nil {
			t.Fatalf("%s: %v", locator, err)
		}
		f := w2.Snapshot().Failures
		if len(f) != 1 || !eq(f[0].FailedNodes, []string{"Run Tests"}) {
			t.Fatalf("%s: failures = %+v", locator, f)
		}
		if f[0].Info.Path != job || f[0].Info.BuildNumber != 7 {
			t.Fatalf("%s: info = %+v", locator, f[0].Info)
		}
	}
}

func TestInvalidLocators(t *testing.T) {
	ctx := context.Background()
	w, fj, _, _ := setup(t, Options{})
	fj.setRuns("pipelines/A/main", run{1, "SUCCESS"})
	invalid, err := w.Init(ctx, []string{"nonsense", "pipelines/A/main"})
	if err != nil || !eq(invalid, []string{"nonsense"}) {
		t.Fatalf("invalid=%v err=%v", invalid, err)
	}
	w2, _, _, _ := setup(t, Options{})
	if _, err := w2.Init(ctx, []string{"nonsense"}); err == nil || !strings.Contains(err.Error(), "No valid pipelines") {
		t.Fatalf("err = %v", err)
	}
}

func TestPollErrorIsIgnoredAndNoFloodAfterFailedInit(t *testing.T) {
	ctx := context.Background()
	w, fj, n, _ := setup(t, Options{})
	job := "pipelines/A/main"
	fj.setRuns(job, run{5, "FAILURE"}, run{4, "FAILURE"})
	fj.down[job] = true
	if _, err := w.Init(ctx, []string{job}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	fj.down[job] = false
	alerts, err := w.Poll(ctx)
	if err != nil || len(alerts) != 0 || len(n.got) != 0 {
		t.Fatalf("alerts=%v notified=%v err=%v", alerts, n.got, err)
	}
	fj.setRuns(job, run{6, "FAILURE"}, run{5, "FAILURE"})
	alerts, _ = w.Poll(ctx)
	if !eq(ids(alerts), []string{"6"}) {
		t.Fatalf("alerts = %v", ids(alerts))
	}
}

func TestPollCancelled(t *testing.T) {
	w, fj, _, _ := setup(t, Options{})
	fj.setRuns("pipelines/A/main", run{1, "SUCCESS"})
	if _, err := w.Init(context.Background(), []string{"pipelines/A/main"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := w.Poll(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestSelectionAndMessage(t *testing.T) {
	ctx := context.Background()
	w, fj, _, c := setup(t, Options{})
	job := "pipelines/A/main"
	fj.setRuns(job, run{3, "FAILURE"}, run{2, "FAILURE"}, run{1, "FAILURE"})
	_, _ = w.Init(ctx, []string{job})
	sel := func() string { f, _ := w.Selected(); return f.Build.ID }
	if sel() != "3" {
		t.Fatalf("selected %s", sel())
	}
	w.Select(-1)
	w.Select(-1)
	w.Select(-1)
	if sel() != "1" {
		t.Fatalf("selected %s", sel())
	}
	w.Select(5)
	if sel() != "3" {
		t.Fatalf("selected %s", sel())
	}
	w.SetMessage("hi")
	if w.Snapshot().Message != "hi" {
		t.Fatal("message missing")
	}
	c.mu.Lock()
	c.now = c.now.Add(time.Minute)
	c.mu.Unlock()
	if w.Snapshot().Message != "" {
		t.Fatal("message should expire")
	}
}

func TestReportRecursesAndBuildsNodeURLs(t *testing.T) {
	ctx := context.Background()
	w, fj, _, _ := setup(t, Options{})
	job := "pipelines/App Fundamentals/main"
	fj.failNode[job+"/9"] = []string{"Downstream"}
	fj.links[job+"/9"] = "/blue/rest/organizations/jenkins/pipelines/Sub/runs/4/"
	fj.failNode["pipelines/Sub/4"] = []string{"Inner"}
	fj.console[job+"/runs/9/nodes/10"] = "outer log"
	fj.console["pipelines/Sub/runs/4/nodes/10"] = "inner log"
	reports, err := w.Report(ctx, jenkins.PipelineInfo{Path: job, BuildNumber: 9})
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 2 || reports[0].DisplayName != "Downstream" || *reports[0].ConsoleOutput != "outer log" ||
		reports[1].DisplayName != "Inner" || *reports[1].ConsoleOutput != "inner log" {
		t.Fatalf("reports = %+v", reports)
	}
	if !strings.Contains(reports[0].URL, "App%20Fundamentals") {
		t.Fatalf("url = %s", reports[0].URL)
	}
}

func TestRunPollsOnTickAndStopsOnCancel(t *testing.T) {
	w, fj, n, c := setup(t, Options{Interval: 30 * time.Second})
	n.sent = make(chan struct{}, 1)
	job := "pipelines/Canvas/main"
	fj.setRuns(job, run{1, "SUCCESS"})
	if _, err := w.Init(context.Background(), []string{job}); err != nil {
		t.Fatal(err)
	}
	var out syncBuf
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx, UI{Out: &out}) }()
	<-c.created
	<-c.created

	fj.setRuns(job, run{2, "FAILURE"}, run{1, "SUCCESS"})
	c.fire(30 * time.Second)
	<-n.sent
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if s := out.String(); !strings.Contains(s, "Watching 1 pipeline (polling every 30s)") || !strings.Contains(s, "Stopped watching.") {
		t.Fatalf("output = %q", s)
	}
}

func TestRunQuitKeyReturnsNil(t *testing.T) {
	w, fj, _, _ := setup(t, Options{})
	fj.setRuns("pipelines/A/main", run{1, "SUCCESS"})
	_, _ = w.Init(context.Background(), []string{"pipelines/A/main"})
	keys := make(chan Key, 1)
	keys <- KeyQuit
	var out syncBuf
	if err := w.Run(context.Background(), UI{Out: &out, Keys: keys, Quiet: true}); err != nil {
		t.Fatal(err)
	}
}

func TestRunCopyKey(t *testing.T) {
	w, fj, _, _ := setup(t, Options{})
	fj.setRuns("pipelines/A/main", run{1, "FAILURE"})
	_, _ = w.Init(context.Background(), []string{"pipelines/A/main"})
	keys := make(chan Key, 2)
	copied := make(chan string, 1)
	ui := UI{Out: &syncBuf{}, Keys: keys, Copy: func(_ context.Context, f Failure) string {
		copied <- f.Build.ID
		return "copied"
	}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx, ui) }()
	keys <- KeyCopy
	if id := <-copied; id != "1" {
		t.Fatalf("copied %s", id)
	}
	cancel()
	<-done
}

type syncBuf struct {
	mu sync.Mutex
	sb strings.Builder
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sb.Write(p)
}

func (b *syncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sb.String()
}

func TestParseKeys(t *testing.T) {
	tests := []struct {
		in   string
		want []Key
	}{
		{"q", []Key{KeyQuit}},
		{"\x03", []Key{KeyInterrupt}},
		{"r", []Key{KeyRefresh}},
		{"c", []Key{KeyCopy}},
		{"k\x1b[A", []Key{KeyUp, KeyUp}},
		{"j\x1b[B\x1bOB", []Key{KeyDown, KeyDown, KeyDown}},
		{"\x1b", nil},
		{"x", nil},
	}
	for _, tt := range tests {
		got := ParseKeys([]byte(tt.in))
		if fmt.Sprint(got) != fmt.Sprint(tt.want) {
			t.Errorf("%q: got %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestCommitMessage(t *testing.T) {
	long := strings.Repeat("a", 60)
	tests := []struct {
		name string
		b    jenkins.BuildSummary
		want string
	}{
		{"none", jenkins.BuildSummary{}, ""},
		{"first line", jenkins.BuildSummary{ChangeSet: []struct {
			CommitID string `json:"commitId"`
			Msg      string `json:"msg"`
		}{{Msg: "one\ntwo"}}}, "one"},
		{"truncated", jenkins.BuildSummary{ChangeSet: []struct {
			CommitID string `json:"commitId"`
			Msg      string `json:"msg"`
		}{{Msg: long}}}, strings.Repeat("a", 47) + "..."},
		{"cause", jenkins.BuildSummary{Causes: []struct {
			ShortDescription string `json:"shortDescription"`
		}{{ShortDescription: "Started by timer"}}}, "Started by timer"},
	}
	for _, tt := range tests {
		if got := CommitMessage(tt.b); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestRender(t *testing.T) {
	now := time.Date(2024, 1, 1, 13, 0, 0, 0, time.Local)
	res := "FAILURE"
	start := now.Add(-time.Hour).Format(time.RFC3339)
	snap := Snapshot{
		Pipelines: []PipelineView{{Name: "Canvas/main", HighWater: 5}},
		Failures:  []Failure{{Pipeline: "Canvas/main", Build: jenkins.BuildSummary{ID: "5", Result: &res, StartTime: &start}, FailedNodes: []string{"Lint"}}},
		LastCheck: now, NextCheck: now.Add(1500 * time.Millisecond), Polled: true,
	}
	got := Render(snap, RenderOptions{Style: output.Styler{}, Now: now, Interval: 60 * time.Second, Screen: true})
	for _, want := range []string{"Watching 1 pipeline (polling every 60s)", "(last: #5)", "Next in 2s", "[↑/↓] select", "▶ ● Canvas/main #5", "✗ Lint"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	plain := Render(Snapshot{Pipelines: snap.Pipelines, Polled: true}, RenderOptions{Style: output.Styler{}, Now: now, Interval: time.Minute})
	if strings.Contains(plain, "[q] quit") || !strings.Contains(plain, "Watching for failures...") {
		t.Errorf("plain render:\n%s", plain)
	}
}

func TestNotificationQuotesCommitMessageWithoutGoEscaping(t *testing.T) {
	runs, err := jenkins.DecodeRuns([]byte(`[{"id":"1","_links":{"self":{"href":"/h"}},"changeSet":[{"commitId":"c","msg":"Fix \"foo\"\tbug"}]}]`))
	if err != nil {
		t.Fatal(err)
	}
	body := notification(Failure{Pipeline: "p", Build: runs[0]}).Body
	if strings.Contains(body, `\"`) || strings.Contains(body, `\t`) {
		t.Errorf("body contains Go escapes: %q", body)
	}
	if !strings.HasPrefix(body, "\"Fix \"foo\"\tbug\"\n") {
		t.Errorf("body = %q", body)
	}
}

func TestInitFailsWhenNothingCanBeReadForAGoodReason(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		code int
		kind apperr.Kind
	}{{404, apperr.KindNotFound}, {401, apperr.KindAuth}, {403, apperr.KindAuth}} {
		w, fj, _, _ := setup(t, Options{})
		job := "pipelines/A/typo"
		fj.code[job] = tc.code
		_, err := w.Init(ctx, []string{job})
		if e, ok := apperr.As(err); !ok || e.Kind != tc.kind {
			t.Errorf("status %d: err = %v, want kind %v", tc.code, err, tc.kind)
		}
	}
}

func TestInitToleratesOutageAndAnyPipelineWorking(t *testing.T) {
	ctx := context.Background()
	w, fj, _, _ := setup(t, Options{})
	good, bad := "pipelines/A/main", "pipelines/A/typo"
	fj.setRuns(good, run{1, "SUCCESS"})
	fj.code[bad] = 404
	if _, err := w.Init(ctx, []string{good, bad}); err != nil {
		t.Fatalf("one working pipeline should be enough: %v", err)
	}
	snap := w.Snapshot()
	if snap.Pipelines[0].Err != "" || !strings.Contains(snap.Pipelines[1].Err, "Job not found") {
		t.Errorf("pipeline errors = %q / %q", snap.Pipelines[0].Err, snap.Pipelines[1].Err)
	}
	out := Render(snap, RenderOptions{Style: output.Styler{}, Now: time.Now(), Interval: time.Minute})
	if !strings.Contains(out, "Error: Job not found") {
		t.Errorf("render hides the error:\n%s", out)
	}

	fj.code[bad] = 0
	fj.setRuns(bad, run{2, "SUCCESS"})
	if _, err := w.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	if e := w.Snapshot().Pipelines[1].Err; e != "" {
		t.Errorf("error should clear after a good poll, got %q", e)
	}
}

func runState(result string) string {
	if result == "UNKNOWN" {
		return "RUNNING"
	}
	return "FINISHED"
}

func TestRunningBuildThatFailsLaterStillAlerts(t *testing.T) {
	ctx := context.Background()
	w, fj, n, _ := setup(t, Options{Notify: true})
	job := "pipelines/Canvas/main"
	fj.setRuns(job, run{5, "SUCCESS"})
	if _, err := w.Init(ctx, []string{job}); err != nil {
		t.Fatal(err)
	}
	fj.setRuns(job, run{6, "UNKNOWN"}, run{5, "SUCCESS"})
	if alerts, err := w.Poll(ctx); err != nil || len(alerts) != 0 {
		t.Fatalf("running build alerted early: %v %v", ids(alerts), err)
	}
	fj.setRuns(job, run{6, "FAILURE"}, run{5, "SUCCESS"})
	alerts, err := w.Poll(ctx)
	if err != nil || !eq(ids(alerts), []string{"6"}) || len(n.got) != 1 {
		t.Fatalf("alerts=%v notified=%d err=%v", ids(alerts), len(n.got), err)
	}
	if again, _ := w.Poll(ctx); len(again) != 0 {
		t.Errorf("duplicate alert: %v", ids(again))
	}
}

func TestBuildsFinishingOutOfOrderAreNotLost(t *testing.T) {
	ctx := context.Background()
	w, fj, _, _ := setup(t, Options{})
	job := "pipelines/Canvas/main"
	fj.setRuns(job, run{5, "SUCCESS"})
	_, _ = w.Init(ctx, []string{job})
	// #7 finishes green while #6 is still running, then #6 fails.
	fj.setRuns(job, run{7, "SUCCESS"}, run{6, "UNKNOWN"}, run{5, "SUCCESS"})
	_, _ = w.Poll(ctx)
	fj.setRuns(job, run{7, "SUCCESS"}, run{6, "FAILURE"}, run{5, "SUCCESS"})
	alerts, _ := w.Poll(ctx)
	if !eq(ids(alerts), []string{"6"}) {
		t.Fatalf("alerts = %v, want [6]", ids(alerts))
	}
}
