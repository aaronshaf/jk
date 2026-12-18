package jenkins

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
)

// WFAPIDescribe fetches pipeline stage details from /wfapi/describe (works without Blue Ocean).
func (o *Operations) WFAPIDescribe(ctx context.Context, locator string) (*WFAPIRun, error) {
	info, err := ParseLocator(locator)
	if err != nil {
		return nil, err
	}
	data, err := o.Client.GetJSON(ctx, ClassicBuildPath(info)+"/wfapi/describe")
	if err != nil {
		if isStatus(err, 404) {
			return nil, buildNotFound(info)
		}
		return nil, err
	}
	var run WFAPIRun
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, validationError("invalid wfapi describe response: %v", err)
	}
	if run.Stages == nil {
		run.Stages = []WFAPIStage{}
	}
	return &run, nil
}

// PendingInputs lists paused pipeline input approvals for a build.
func (o *Operations) PendingInputs(ctx context.Context, locator string) ([]PendingInput, error) {
	info, err := ParseLocator(locator)
	if err != nil {
		return nil, err
	}
	data, err := o.Client.GetJSON(ctx, ClassicBuildPath(info)+"/wfapi/pendingInputActions")
	if err != nil {
		if isStatus(err, 404) {
			return nil, buildNotFound(info)
		}
		return nil, err
	}
	var inputs []PendingInput
	if err := json.Unmarshal(data, &inputs); err != nil {
		return nil, validationError("invalid pending inputs response: %v", err)
	}
	if inputs == nil {
		return []PendingInput{}, nil
	}
	return inputs, nil
}

// ProceedInput approves a paused pipeline input step.
func (o *Operations) ProceedInput(ctx context.Context, locator, inputID string) error {
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	if strings.TrimSpace(inputID) == "" {
		return apperr.New(apperr.KindUsage, "Input ID is required")
	}
	apiPath := fmt.Sprintf("%s/input/%s/proceedEmpty", ClassicBuildPath(info), encodeSegment(inputID))
	if _, err := o.Client.PostForm(ctx, apiPath, nil); err != nil {
		if isStatus(err, 404) {
			return apperr.New(apperr.KindNotFound, "Input %q not found on build %s/%d", inputID, info.Path, info.BuildNumber)
		}
		return err
	}
	return nil
}

// AbortInput aborts a paused pipeline input step.
func (o *Operations) AbortInput(ctx context.Context, locator, inputID string) error {
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	if strings.TrimSpace(inputID) == "" {
		return apperr.New(apperr.KindUsage, "Input ID is required")
	}
	apiPath := fmt.Sprintf("%s/input/%s/abort", ClassicBuildPath(info), encodeSegment(inputID))
	if _, err := o.Client.PostForm(ctx, apiPath, nil); err != nil {
		if isStatus(err, 404) {
			return apperr.New(apperr.KindNotFound, "Input %q not found on build %s/%d", inputID, info.Path, info.BuildNumber)
		}
		return err
	}
	return nil
}

// WFAPINodeLogResponse is returned by /execution/node/{id}/wfapi/log.
type WFAPINodeLogResponse struct {
	NodeID     string `json:"nodeId"`
	NodeStatus string `json:"nodeStatus,omitempty"`
	Length     int64  `json:"length"`
	HasMore    bool   `json:"hasMore"`
	Text       string `json:"text"`
}

// WFAPINodeLog fetches a pipeline stage/node log without requiring Blue Ocean.
func (o *Operations) WFAPINodeLog(ctx context.Context, locator, nodeID string) (*WFAPINodeLogResponse, error) {
	info, err := ParseLocator(locator)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(nodeID) == "" {
		return nil, apperr.New(apperr.KindUsage, "Node ID is required")
	}
	apiPath := fmt.Sprintf("%s/execution/node/%s/wfapi/log", ClassicBuildPath(info), encodeSegment(nodeID))
	data, err := o.Client.GetJSON(ctx, apiPath)
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Node %s not found on build %s/%d", nodeID, info.Path, info.BuildNumber)
		}
		return nil, err
	}
	var out WFAPINodeLogResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, validationError("invalid wfapi log response: %v", err)
	}
	return &out, nil
}

// SubmitInput approves a paused pipeline input step with optional parameter values.
func (o *Operations) SubmitInput(ctx context.Context, locator, inputID string, params map[string]string) error {
	if len(params) == 0 {
		return o.ProceedInput(ctx, locator, inputID)
	}
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	if strings.TrimSpace(inputID) == "" {
		return apperr.New(apperr.KindUsage, "Input ID is required")
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pList := make([]map[string]string, 0, len(keys))
	for _, k := range keys {
		pList = append(pList, map[string]string{"name": k, "value": params[k]})
	}
	payload, _ := json.Marshal(map[string]any{"parameter": pList})
	form := url.Values{
		"json":    {string(payload)},
		"proceed": {"Proceed"},
	}
	apiPath := fmt.Sprintf("%s/input/%s/submit", ClassicBuildPath(info), encodeSegment(inputID))
	if _, err := o.Client.PostForm(ctx, apiPath, form); err != nil {
		if isStatus(err, 404) {
			return apperr.New(apperr.KindNotFound, "Input %q not found on build %s/%d", inputID, info.Path, info.BuildNumber)
		}
		return err
	}
	return nil
}

// WFAPINodeDetail describes a single stage/node from /execution/node/{id}/wfapi/describe.
type WFAPINodeDetail struct {
	ID                  string       `json:"id"`
	Name                string       `json:"name"`
	Status              string       `json:"status"`
	StartTimeMillis     int64        `json:"startTimeMillis"`
	DurationMillis      int64        `json:"durationMillis"`
	PauseDurationMillis int64        `json:"pauseDurationMillis,omitempty"`
	StageFlowNodes      []WFAPIStage `json:"stageFlowNodes,omitempty"`
}

// WFAPIRuns lists recent pipeline runs via /wfapi/runs (works without Blue Ocean).
func (o *Operations) WFAPIRuns(ctx context.Context, jobLocator string) ([]WFAPIRun, error) {
	job, err := ParseJobLocator(jobLocator)
	if err != nil {
		return nil, err
	}
	data, err := o.Client.GetJSON(ctx, ClassicJobPath(job.Path)+"/wfapi/runs")
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
		}
		return nil, err
	}
	var runs []WFAPIRun
	if err := json.Unmarshal(data, &runs); err != nil {
		return nil, validationError("invalid wfapi runs response: %v", err)
	}
	if runs == nil {
		return []WFAPIRun{}, nil
	}
	return runs, nil
}

// WFAPINodeDescribe fetches child flow nodes for a stage via /execution/node/{id}/wfapi/describe.
func (o *Operations) WFAPINodeDescribe(ctx context.Context, locator, nodeID string) (*WFAPINodeDetail, error) {
	info, err := ParseLocator(locator)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(nodeID) == "" {
		return nil, apperr.New(apperr.KindUsage, "Node ID is required")
	}
	apiPath := fmt.Sprintf("%s/execution/node/%s/wfapi/describe", ClassicBuildPath(info), encodeSegment(nodeID))
	data, err := o.Client.GetJSON(ctx, apiPath)
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Node %s not found on build %s/%d", nodeID, info.Path, info.BuildNumber)
		}
		return nil, err
	}
	var out WFAPINodeDetail
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, validationError("invalid wfapi node describe response: %v", err)
	}
	return &out, nil
}

// WFAPIStage is a pipeline stage from /wfapi/describe.
type WFAPIStage struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Status              string `json:"status"`
	StartTimeMillis     int64  `json:"startTimeMillis"`
	DurationMillis      int64  `json:"durationMillis"`
	PauseDurationMillis int64  `json:"pauseDurationMillis,omitempty"`
}

// WFAPIRun is the pipeline run summary from /wfapi/describe.
type WFAPIRun struct {
	ID                  string       `json:"id"`
	Name                string       `json:"name"`
	Status              string       `json:"status"`
	StartTimeMillis     int64        `json:"startTimeMillis"`
	EndTimeMillis       int64        `json:"endTimeMillis"`
	DurationMillis      int64        `json:"durationMillis"`
	QueueDurationMillis int64        `json:"queueDurationMillis,omitempty"`
	PauseDurationMillis int64        `json:"pauseDurationMillis,omitempty"`
	Stages              []WFAPIStage `json:"stages"`
}

// PendingInput represents a paused pipeline input step (/wfapi/pendingInputActions).
type PendingInput struct {
	ID         string `json:"id"`
	Message    string `json:"message"`
	ProceedURL string `json:"proceedUrl,omitempty"`
	AbortURL   string `json:"abortUrl,omitempty"`
	Submitter  string `json:"submitter,omitempty"`
}
