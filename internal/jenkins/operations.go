package jenkins

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/aaronshaf/jk/internal/apperr"
)

// Operations are the high-level Jenkins queries and actions jk performs.
type Operations struct {
	Client *Client
}

func isStatus(err error, code int) bool {
	e, ok := apperr.As(err)
	return ok && e.Kind == apperr.KindNetwork && e.StatusCode == code
}

func buildNotFound(info PipelineInfo) error {
	return apperr.New(apperr.KindNotFound, "Build not found: %s/%d", info.Path, info.BuildNumber)
}

// Nodes returns every node of a build.
func (o *Operations) Nodes(ctx context.Context, info PipelineInfo) ([]BuildNode, error) {
	data, err := o.Client.GetJSON(ctx, NodesAPIPath(info))
	if err != nil {
		if isStatus(err, 404) {
			return nil, buildNotFound(info)
		}
		return nil, err
	}
	return DecodeNodes(data)
}

// BuildNodes parses locator and returns the build's nodes.
func (o *Operations) BuildNodes(ctx context.Context, locator string) ([]BuildNode, error) {
	info, err := ParseLocator(locator)
	if err != nil {
		return nil, err
	}
	return o.Nodes(ctx, info)
}

// NodeConsole returns the console log of one node.
func (o *Operations) NodeConsole(ctx context.Context, info PipelineInfo, nodeID string) (string, error) {
	out, err := o.Client.GetText(ctx, NodeConsoleAPIPath(info, nodeID))
	if err != nil {
		if isStatus(err, 404) {
			return "", apperr.New(apperr.KindNotFound, "Node not found: %s in build %s/%d", nodeID, info.Path, info.BuildNumber)
		}
		return "", err
	}
	return out, nil
}

// StreamNodeConsole copies a node's console log to w as it arrives.
func (o *Operations) StreamNodeConsole(ctx context.Context, info PipelineInfo, nodeID string, w io.Writer) error {
	err := o.Client.Stream(ctx, NodeConsoleAPIPath(info, nodeID), "text/plain", func(r io.Reader) error {
		_, err := io.Copy(w, r)
		return err
	})
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "Node not found: %s in build %s/%d", nodeID, info.Path, info.BuildNumber)
	}
	return err
}

// Builds lists recent builds of a job.
func (o *Operations) Builds(ctx context.Context, locator string, limit int) ([]BuildSummary, error) {
	builds, _, err := o.BuildsPage(ctx, locator, 0, limit)
	return builds, err
}

// MaxBuildsPerRequest is the largest page asked of Blue Ocean in one call.
const MaxBuildsPerRequest = 100

// BuildsPage lists builds starting at offset (newest first). A limit of 0
// means every remaining build, fetched in pages of MaxBuildsPerRequest. more
// is true when older builds exist beyond the returned window.
func (o *Operations) BuildsPage(ctx context.Context, locator string, offset, limit int) (builds []BuildSummary, more bool, err error) {
	if offset < 0 || limit < 0 {
		return nil, false, validationError("offset and limit must not be negative")
	}
	job, err := ParseJobLocator(locator)
	if err != nil {
		return nil, false, err
	}
	builds = []BuildSummary{}
	for {
		want := MaxBuildsPerRequest
		if limit > 0 {
			// One extra build tells us whether an older page exists.
			want = min(limit-len(builds)+1, MaxBuildsPerRequest)
		}
		data, err := o.Client.GetJSON(ctx, RunsPageAPIPath(job, offset+len(builds), want))
		if err != nil {
			if isStatus(err, 404) {
				return nil, false, apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
			}
			return nil, false, err
		}
		page, err := DecodeRuns(data)
		if err != nil {
			return nil, false, err
		}
		builds = append(builds, page...)
		if limit > 0 && len(builds) > limit {
			return builds[:limit], true, nil
		}
		if len(page) < want || len(page) == 0 {
			return builds, false, nil
		}
	}
}

// Stop aborts a running build.
func (o *Operations) Stop(ctx context.Context, locator string) error {
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	if err := o.Client.Post(ctx, ClassicStopPath(info)); err != nil {
		if isStatus(err, 404) {
			return buildNotFound(info)
		}
		return err
	}
	return nil
}

// Retrigger replays a build, or restarts it from stage when stage is set.
func (o *Operations) Retrigger(ctx context.Context, locator, stage string) error {
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	var errPost error
	if stage != "" {
		errPost = o.Client.Post(ctx, ClassicRestartStagePath(info, stage))
	} else {
		errPost = o.Client.PostJSON(ctx, ReplayPath(info), []byte("{}"))
	}
	if errPost != nil {
		if isStatus(errPost, 404) {
			return buildNotFound(info)
		}
		return errPost
	}
	return nil
}

// DefaultConcurrency bounds parallel requests during failure collection.
const DefaultConcurrency = 8

// FailureOptions controls FailureReport.
type FailureOptions struct {
	// Recursive also collects failures of sub-builds.
	Recursive bool
	// Console, when set, fetches each failed node's log and stores whatever
	// it returns as the report's console output. The reader streams, so a
	// filter that keeps only a few lines never holds the whole log.
	Console func(io.Reader) (string, error)
	// Concurrency bounds parallel requests; zero means DefaultConcurrency.
	Concurrency int
}

// FailureReport lists the failed nodes of a build and, optionally, of its
// sub-builds. Requests run in parallel but the result order is the same as a
// sequential depth-first walk: a build's own failures first, then those of its
// sub-builds in link order.
func (o *Operations) FailureReport(ctx context.Context, locator string, opts FailureOptions) ([]FailureReport, error) {
	root, err := ParseLocator(locator)
	if err != nil {
		return nil, err
	}
	conc := opts.Concurrency
	if conc <= 0 {
		conc = DefaultConcurrency
	}
	graph := o.crawl(ctx, root, opts.Recursive, conc)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Walk the fetched builds in depth-first order, which fixes the output
	// order and the first error to report.
	type pending struct {
		info PipelineInfo
		node BuildNode
	}
	var order []pending
	visited := map[string]bool{}
	var walk func(info PipelineInfo, isRoot bool) error
	walk = func(info PipelineInfo, isRoot bool) error {
		k := buildKey(info)
		if visited[k] {
			return nil
		}
		visited[k] = true
		res := graph[k]
		if res.err != nil {
			// A sub-build that no longer exists is skipped.
			if e, ok := apperr.As(res.err); !isRoot && ok && e.Kind == apperr.KindNotFound {
				return nil
			}
			return res.err
		}
		for _, n := range res.nodes {
			if n.Result != nil && *n.Result == "FAILURE" {
				order = append(order, pending{info, n})
			}
		}
		if opts.Recursive {
			for _, sub := range subBuildLinks(res.nodes) {
				if err := walk(sub, false); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(root, true); err != nil {
		return nil, err
	}

	reports := make([]FailureReport, len(order))
	for i, p := range order {
		reports[i] = FailureReport{
			Pipeline:    p.info.Path,
			BuildNumber: p.info.BuildNumber,
			NodeID:      p.node.ID,
			DisplayName: p.node.DisplayName,
			Result:      *p.node.Result,
			URL:         NodeWebURL(o.Client.BaseURL(), p.info, p.node.ID),
		}
	}
	if opts.Console == nil {
		return reports, nil
	}
	errs := make([]error, len(order))
	parallel(ctx, conc, len(order), func(i int) {
		var out string
		err := o.Client.Stream(ctx, NodeConsoleAPIPath(order[i].info, order[i].node.ID), "text/plain", func(r io.Reader) error {
			var ferr error
			out, ferr = opts.Console(r)
			return ferr
		})
		switch {
		case isStatus(err, 404):
			// A node without a log (skipped or still queued) should not hide
			// the other failures.
		case err != nil:
			errs[i] = err
		default:
			reports[i].ConsoleOutput = &out
		}
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return reports, nil
}

func buildKey(info PipelineInfo) string { return fmt.Sprintf("%s/%d", info.Path, info.BuildNumber) }

type buildResult struct {
	nodes []BuildNode
	err   error
}

// crawl fetches the root build and, when recursive, every build reachable
// through sub-build links, at most conc requests at a time. Each build is
// fetched once, however many links point at it.
func (o *Operations) crawl(ctx context.Context, root PipelineInfo, recursive bool, conc int) map[string]buildResult {
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		results = map[string]buildResult{}
		claimed = map[string]bool{}
		sem     = make(chan struct{}, conc)
		visit   func(info PipelineInfo)
	)
	visit = func(info PipelineInfo) {
		k := buildKey(info)
		mu.Lock()
		if claimed[k] {
			mu.Unlock()
			return
		}
		claimed[k] = true
		mu.Unlock()

		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			nodes, err := o.Nodes(ctx, info)
			<-sem
			mu.Lock()
			results[k] = buildResult{nodes, err}
			mu.Unlock()
			if err == nil && recursive {
				for _, sub := range subBuildLinks(nodes) {
					visit(sub)
				}
			}
		}()
	}
	visit(root)
	wg.Wait()
	return results
}

// parallel runs fn(0..n-1) with at most conc running at once.
func parallel(ctx context.Context, conc, n int, fn func(i int)) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, conc)
	for i := 0; i < n; i++ {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			fn(i)
		}(i)
	}
	wg.Wait()
}

func subBuildLinks(nodes []BuildNode) []PipelineInfo {
	seen := map[string]bool{}
	var links []PipelineInfo
	for _, n := range nodes {
		for _, a := range n.Actions {
			if a.Link == nil || a.Link.Href == "" {
				continue
			}
			info, err := ParseLocator(a.Link.Href)
			if err != nil {
				continue
			}
			k := fmt.Sprintf("%s/%d", info.Path, info.BuildNumber)
			if seen[k] {
				continue
			}
			seen[k] = true
			links = append(links, info)
		}
	}
	return links
}
