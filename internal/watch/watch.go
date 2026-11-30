// Package watch polls Jenkins pipelines and reports new failed builds.
package watch

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/jenkins"
	"github.com/aaronshaf/jk/internal/output"
	"github.com/aaronshaf/jk/internal/platform"
)

const (
	// MaxRecentFailures bounds the failure list.
	MaxRecentFailures = 10
	initialBuilds     = 30
)

// Notifier delivers desktop notifications.
type Notifier interface {
	Notify(ctx context.Context, n platform.Notification)
}

// Options configure a Watcher.
type Options struct {
	Interval time.Duration
	Limit    int
	Notify   bool
}

// Failure is a failed build seen by the watcher.
type Failure struct {
	Pipeline    string
	Info        jenkins.PipelineInfo
	Build       jenkins.BuildSummary
	FailedNodes []string
}

type pipeline struct {
	locator   string
	job       jenkins.JobInfo
	name      string
	highWater int
	seen      map[int]bool
	primed    bool
	lastErr   string
	lastCause error
}

// PipelineView is the display state of one watched pipeline.
type PipelineView struct {
	Name      string
	HighWater int
	Err       string
}

// Snapshot is a consistent copy of the state for rendering.
type Snapshot struct {
	Pipelines []PipelineView
	Failures  []Failure
	Selected  int
	LastCheck time.Time
	NextCheck time.Time
	Polled    bool
	Message   string
}

// Watcher holds the polling state.
type Watcher struct {
	src      Source
	notifier Notifier
	clock    Clock
	opts     Options

	pollMu    sync.Mutex
	pipelines []*pipeline

	mu         sync.Mutex
	failures   []Failure
	selected   int
	lastCheck  time.Time
	nextCheck  time.Time
	polled     bool
	message    string
	messageEnd time.Time
}

// New builds a Watcher. notifier may be nil.
func New(src Source, notifier Notifier, clock Clock, opts Options) *Watcher {
	return &Watcher{src: src, notifier: notifier, clock: clock, opts: opts}
}

// Init validates locators, records each pipeline's newest build as its high
// water mark and loads recent failures without alerting. It returns the
// locators that did not parse. It fails when none are usable.
func (w *Watcher) Init(ctx context.Context, locators []string) ([]string, error) {
	var invalid []string
	for _, l := range locators {
		job, err := jenkins.ParseJobLocator(l)
		if err != nil {
			invalid = append(invalid, l)
			continue
		}
		w.pipelines = append(w.pipelines, &pipeline{
			locator: l,
			job:     job,
			name:    strings.TrimPrefix(job.Path, "pipelines/"),
		})
	}
	if len(w.pipelines) == 0 {
		return invalid, apperr.New(apperr.KindUsage, "No valid pipelines to watch")
	}
	w.pollMu.Lock()
	defer w.pollMu.Unlock()
	if _, err := w.fetch(ctx, initialBuilds, false); err != nil {
		return invalid, err
	}
	return invalid, w.initError()
}

// initError reports a failure that retrying will not fix, such as bad
// credentials or a pipeline that does not exist, when no pipeline could be
// read. A plain network outage is tolerated: polling keeps trying.
func (w *Watcher) initError() error {
	var first error
	for _, p := range w.pipelines {
		if p.lastCause == nil {
			return nil
		}
		if first == nil {
			first = p.lastCause
		}
	}
	if e, ok := apperr.As(first); ok && e.Kind == apperr.KindNetwork {
		return nil
	}
	if _, ok := apperr.As(first); !ok {
		return nil
	}
	return first
}

// Poll fetches recent builds and returns failures that are new since the last
// poll. A poll already in progress makes this a no-op.
func (w *Watcher) Poll(ctx context.Context) ([]Failure, error) {
	if !w.pollMu.TryLock() {
		return nil, nil
	}
	defer w.pollMu.Unlock()
	return w.fetch(ctx, w.opts.Limit, w.opts.Notify)
}

func (w *Watcher) fetch(ctx context.Context, limit int, notify bool) ([]Failure, error) {
	var alerts, added []Failure
	for _, p := range w.pipelines {
		builds, err := w.src.Builds(ctx, p.locator, limit)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			w.mu.Lock()
			p.lastErr, p.lastCause = err.Error(), err
			w.mu.Unlock()
			continue
		}
		w.mu.Lock()
		p.lastErr, p.lastCause = "", nil
		w.mu.Unlock()
		found := w.scan(ctx, p, builds)
		if p.primed {
			alerts = append(alerts, found...)
		}
		p.primed = true
		added = append(added, found...)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if notify && w.notifier != nil {
		for _, f := range alerts {
			w.notifier.Notify(ctx, notification(f))
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.failures = append(w.failures, added...)
	w.sortAndTrim()
	if len(added) > 0 || !w.polled {
		w.selected = len(w.failures) - 1
	}
	w.selected = max(0, min(w.selected, len(w.failures)-1))
	now := w.clock.Now()
	w.polled = true
	w.lastCheck = now
	w.nextCheck = now.Add(w.opts.Interval)
	return alerts, nil
}

// scan returns failures with an id above the pipeline's high water mark and
// raises the mark to the newest id seen.
func (w *Watcher) scan(ctx context.Context, p *pipeline, builds []jenkins.BuildSummary) []Failure {
	var found []Failure
	newest, oldest := p.highWater, 0
	if p.seen == nil {
		p.seen = map[int]bool{}
	}
	for _, b := range builds {
		id, err := strconv.Atoi(b.ID)
		if err != nil {
			continue
		}
		newest = max(newest, id)
		if oldest == 0 || id < oldest {
			oldest = id
		}
		// Builds that are still running are looked at again on the next poll,
		// so a build that fails after we first saw it still alerts. Parallel
		// builds can finish out of order, which rules out a simple watermark.
		if !finished(b) || p.seen[id] {
			continue
		}
		p.seen[id] = true
		if *b.Result != "FAILURE" {
			continue
		}
		info := jenkins.PipelineInfo{Path: p.job.Path, BuildNumber: id}
		found = append(found, Failure{Pipeline: p.name, Info: info, Build: b, FailedNodes: w.failedNodes(ctx, info)})
	}
	for id := range p.seen {
		if id < oldest {
			delete(p.seen, id)
		}
	}
	w.mu.Lock()
	p.highWater = newest
	w.mu.Unlock()
	return found
}

// finished reports whether a build has a final result.
func finished(b jenkins.BuildSummary) bool {
	if b.State != nil && *b.State != "FINISHED" {
		return false
	}
	return b.Result != nil && *b.Result != "UNKNOWN"
}

func (w *Watcher) failedNodes(ctx context.Context, info jenkins.PipelineInfo) []string {
	nodes, err := w.src.Nodes(ctx, info)
	if err != nil {
		return nil
	}
	var names []string
	for _, n := range nodes {
		if n.Result != nil && *n.Result == "FAILURE" {
			names = append(names, n.DisplayName)
		}
	}
	return names
}

func (w *Watcher) sortAndTrim() {
	sort.SliceStable(w.failures, func(i, j int) bool {
		return startTime(w.failures[i].Build).Before(startTime(w.failures[j].Build))
	})
	if n := len(w.failures); n > MaxRecentFailures {
		w.failures = append([]Failure(nil), w.failures[n-MaxRecentFailures:]...)
	}
}

var startLayouts = []string{"2006-01-02T15:04:05.000-0700", time.RFC3339Nano, time.RFC3339}

func startTime(b jenkins.BuildSummary) time.Time {
	if b.StartTime == nil {
		return time.Time{}
	}
	for _, l := range startLayouts {
		if t, err := time.Parse(l, *b.StartTime); err == nil {
			return t
		}
	}
	return time.Time{}
}

// CommitMessage is the first commit line (max 50 chars) or the first cause.
func CommitMessage(b jenkins.BuildSummary) string {
	if len(b.ChangeSet) > 0 {
		line, _, _ := strings.Cut(output.CleanText(b.ChangeSet[0].Msg), "\n")
		if r := []rune(line); len(r) > 50 {
			return string(r[:47]) + "..."
		}
		return line
	}
	if len(b.Causes) > 0 {
		return output.CleanLine(b.Causes[0].ShortDescription)
	}
	return ""
}

func notification(f Failure) platform.Notification {
	count := "Build failed"
	if n := len(f.FailedNodes); n > 0 {
		count = fmt.Sprintf("%d failed stage", n)
		if n > 1 {
			count += "s"
		}
	}
	body := count
	if msg := CommitMessage(f.Build); msg != "" {
		body = fmt.Sprintf("\"%s\"\n%s", msg, count)
	}
	return platform.Notification{
		Title:    "Jenkins Build Failed",
		Subtitle: fmt.Sprintf("%s #%s", f.Pipeline, f.Build.ID),
		Body:     body,
		Sound:    true,
	}
}

// Snapshot copies the current state.
func (w *Watcher) Snapshot() Snapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := Snapshot{
		Failures:  append([]Failure(nil), w.failures...),
		Selected:  w.selected,
		LastCheck: w.lastCheck,
		NextCheck: w.nextCheck,
		Polled:    w.polled,
	}
	for _, p := range w.pipelines {
		s.Pipelines = append(s.Pipelines, PipelineView{Name: p.name, HighWater: p.highWater, Err: p.lastErr})
	}
	if w.clock.Now().Before(w.messageEnd) {
		s.Message = w.message
	}
	return s
}

// Select moves the selection by delta, staying in range.
func (w *Watcher) Select(delta int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.failures) > 0 {
		w.selected = max(0, min(len(w.failures)-1, w.selected+delta))
	}
}

// Selected returns the selected failure.
func (w *Watcher) Selected() (Failure, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.selected < 0 || w.selected >= len(w.failures) {
		return Failure{}, false
	}
	return w.failures[w.selected], true
}

// SetMessage shows msg in the status area for a few seconds.
func (w *Watcher) SetMessage(msg string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.message = msg
	w.messageEnd = w.clock.Now().Add(5 * time.Second)
}

// Report collects failed nodes with console output for a build and its
// sub-builds.
func (w *Watcher) Report(ctx context.Context, info jenkins.PipelineInfo) ([]jenkins.FailureReport, error) {
	return w.report(ctx, info, map[string]bool{})
}

func (w *Watcher) report(ctx context.Context, info jenkins.PipelineInfo, visited map[string]bool) ([]jenkins.FailureReport, error) {
	key := fmt.Sprintf("%s/%d", info.Path, info.BuildNumber)
	if visited[key] {
		return nil, nil
	}
	visited[key] = true

	nodes, err := w.src.Nodes(ctx, info)
	if err != nil {
		return nil, err
	}
	var reports []jenkins.FailureReport
	for _, n := range nodes {
		if n.Result == nil || *n.Result != "FAILURE" {
			continue
		}
		out, err := w.src.NodeConsole(ctx, info, n.ID)
		if err != nil {
			return nil, err
		}
		reports = append(reports, jenkins.FailureReport{
			Pipeline:      info.Path,
			BuildNumber:   info.BuildNumber,
			NodeID:        n.ID,
			DisplayName:   n.DisplayName,
			Result:        *n.Result,
			URL:           jenkins.NodeWebURL(w.src.BaseURL(), info, n.ID),
			ConsoleOutput: &out,
		})
	}
	for _, n := range nodes {
		for _, a := range n.Actions {
			if a.Link == nil || a.Link.Href == "" {
				continue
			}
			sub, err := jenkins.ParseLocator(a.Link.Href)
			if err != nil {
				continue
			}
			subReports, err := w.report(ctx, sub, visited)
			if err != nil {
				if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
					continue
				}
				return nil, err
			}
			reports = append(reports, subReports...)
		}
	}
	return reports, nil
}
