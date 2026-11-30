package watch

import (
	"context"

	"github.com/aaronshaf/jk/internal/jenkins"
)

// Source is the Jenkins access the watcher needs.
type Source interface {
	Builds(ctx context.Context, locator string, limit int) ([]jenkins.BuildSummary, error)
	Nodes(ctx context.Context, info jenkins.PipelineInfo) ([]jenkins.BuildNode, error)
	NodeConsole(ctx context.Context, info jenkins.PipelineInfo, nodeID string) (string, error)
	BaseURL() string
}

// OpsSource adapts jenkins.Operations to Source.
type OpsSource struct{ Ops *jenkins.Operations }

func (s OpsSource) Builds(ctx context.Context, locator string, limit int) ([]jenkins.BuildSummary, error) {
	return s.Ops.Builds(ctx, locator, limit)
}

func (s OpsSource) Nodes(ctx context.Context, info jenkins.PipelineInfo) ([]jenkins.BuildNode, error) {
	return s.Ops.Nodes(ctx, info)
}

func (s OpsSource) NodeConsole(ctx context.Context, info jenkins.PipelineInfo, nodeID string) (string, error) {
	return s.Ops.NodeConsole(ctx, info, nodeID)
}

func (s OpsSource) BaseURL() string { return s.Ops.Client.BaseURL() }
