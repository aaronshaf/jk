package jenkins

import (
	"context"
	"errors"
	"fmt"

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

// Builds lists recent builds of a job.
func (o *Operations) Builds(ctx context.Context, locator string, limit int) ([]BuildSummary, error) {
	job, err := ParseJobLocator(locator)
	if err != nil {
		return nil, err
	}
	data, err := o.Client.GetJSON(ctx, RunsAPIPath(job, limit))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
		}
		return nil, err
	}
	return DecodeRuns(data)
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
	path := ReplayPath(info)
	if stage != "" {
		path = ClassicRestartStagePath(info, stage)
	}
	if err := o.Client.Post(ctx, path); err != nil {
		if isStatus(err, 404) {
			return buildNotFound(info)
		}
		return err
	}
	return nil
}

// FailureReport lists failed nodes of a build. Recursive also walks sub-builds.
func (o *Operations) FailureReport(ctx context.Context, locator string, includeConsole, recursive bool) ([]FailureReport, error) {
	info, err := ParseLocator(locator)
	if err != nil {
		return nil, err
	}
	if !recursive {
		nodes, err := o.Nodes(ctx, info)
		if err != nil {
			return nil, err
		}
		return o.reportsFor(ctx, info, nodes, includeConsole)
	}
	return o.recursive(ctx, info, includeConsole, map[string]bool{})
}

func (o *Operations) reportsFor(ctx context.Context, info PipelineInfo, nodes []BuildNode, includeConsole bool) ([]FailureReport, error) {
	reports := []FailureReport{}
	for _, n := range nodes {
		if n.Result == nil || *n.Result != "FAILURE" {
			continue
		}
		r := FailureReport{
			Pipeline:    info.Path,
			BuildNumber: info.BuildNumber,
			NodeID:      n.ID,
			DisplayName: n.DisplayName,
			Result:      *n.Result,
			URL:         NodeWebURL(o.Client.BaseURL(), info, n.ID),
		}
		if includeConsole {
			out, err := o.Client.GetText(ctx, NodeConsoleAPIPath(info, n.ID))
			switch {
			case isStatus(err, 404):
				// A node without a log (skipped or still queued) should not
				// hide the other failures.
			case err != nil:
				return nil, err
			default:
				r.ConsoleOutput = &out
			}
		}
		reports = append(reports, r)
	}
	return reports, nil
}

func (o *Operations) recursive(ctx context.Context, info PipelineInfo, includeConsole bool, visited map[string]bool) ([]FailureReport, error) {
	key := fmt.Sprintf("%s/%d", info.Path, info.BuildNumber)
	if visited[key] {
		return []FailureReport{}, nil
	}
	visited[key] = true

	nodes, err := o.Nodes(ctx, info)
	if err != nil {
		return nil, err
	}
	reports, err := o.reportsFor(ctx, info, nodes, includeConsole)
	if err != nil {
		return nil, err
	}
	for _, sub := range subBuildLinks(nodes) {
		subReports, err := o.recursive(ctx, sub, includeConsole, visited)
		if err != nil {
			if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound && !errors.Is(err, context.Canceled) {
				continue
			}
			return nil, err
		}
		reports = append(reports, subReports...)
	}
	return reports, nil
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
