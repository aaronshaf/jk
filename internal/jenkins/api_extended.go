package jenkins

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
)

var queueItemIDRegex = regexp.MustCompile(`/queue/item/(\d+)`)

// ClassicJobPath returns /job/a/job/b for a decoded job path "pipelines/a/b" or "a/b".
func ClassicJobPath(jobPath string) string {
	trimmed := strings.Trim(jobPath, "/")
	trimmed = strings.TrimPrefix(trimmed, "pipelines/")
	if trimmed == "" || trimmed == "pipelines" {
		return ""
	}
	parts := strings.Split(trimmed, "/")
	var b strings.Builder
	for _, p := range parts {
		b.WriteString("/job/")
		b.WriteString(encodeSegment(p))
	}
	return b.String()
}

// ClassicBuildPath returns /job/a/job/b/42 for a PipelineInfo.
func ClassicBuildPath(info PipelineInfo) string {
	return fmt.Sprintf("/%s/%d", classicPath(info), info.BuildNumber)
}

// Jobs lists jobs/folders at the root (folderLocator == "") or inside a folder.
func (o *Operations) Jobs(ctx context.Context, folderLocator string) ([]JobEntry, error) {
	prefix := ""
	if strings.TrimSpace(folderLocator) != "" {
		job, err := ParseJobLocator(folderLocator)
		if err != nil {
			return nil, err
		}
		prefix = ClassicJobPath(job.Path)
	}
	const tree = "jobs[name,fullName,url,color,_class,description]"
	data, err := o.Client.GetJSON(ctx, prefix+"/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Folder not found: %s", folderLocator)
		}
		return nil, err
	}
	var payload struct {
		Jobs []JobEntry `json:"jobs"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid jobs response: %v", err)
	}
	if payload.Jobs == nil {
		return []JobEntry{}, nil
	}
	return payload.Jobs, nil
}

// JobDetail returns classic metadata and parameter definitions for a job.
func (o *Operations) JobDetail(ctx context.Context, locator string) (*JobDetail, error) {
	job, err := ParseJobLocator(locator)
	if err != nil {
		return nil, err
	}
	const tree = "name,fullName,url,description,buildable,color,inQueue,nextBuildNumber,lastBuild[number,url],lastSuccessfulBuild[number,url],lastFailedBuild[number,url],property[parameterDefinitions[name,type,description,defaultParameterValue[value],choices]]"
	data, err := o.Client.GetJSON(ctx, ClassicJobPath(job.Path)+"/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
		}
		return nil, err
	}
	var raw struct {
		Name                string    `json:"name"`
		FullName            string    `json:"fullName"`
		URL                 string    `json:"url"`
		Description         string    `json:"description"`
		Buildable           bool      `json:"buildable"`
		Color               string    `json:"color"`
		InQueue             bool      `json:"inQueue"`
		NextBuildNumber     int       `json:"nextBuildNumber"`
		LastBuild           *BuildRef `json:"lastBuild"`
		LastSuccessfulBuild *BuildRef `json:"lastSuccessfulBuild"`
		LastFailedBuild     *BuildRef `json:"lastFailedBuild"`
		Property            []struct {
			ParameterDefinitions []struct {
				Name                  string   `json:"name"`
				Type                  string   `json:"type"`
				Description           string   `json:"description"`
				Choices               []string `json:"choices"`
				DefaultParameterValue *struct {
					Value any `json:"value"`
				} `json:"defaultParameterValue"`
			} `json:"parameterDefinitions"`
		} `json:"property"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, validationError("invalid job detail response: %v", err)
	}
	detail := &JobDetail{
		Name:                raw.Name,
		FullName:            raw.FullName,
		URL:                 raw.URL,
		Description:         raw.Description,
		Buildable:           raw.Buildable,
		Color:               raw.Color,
		InQueue:             raw.InQueue,
		NextBuildNumber:     raw.NextBuildNumber,
		LastBuild:           raw.LastBuild,
		LastSuccessfulBuild: raw.LastSuccessfulBuild,
		LastFailedBuild:     raw.LastFailedBuild,
	}
	for _, prop := range raw.Property {
		for _, pd := range prop.ParameterDefinitions {
			var def any
			if pd.DefaultParameterValue != nil {
				def = pd.DefaultParameterValue.Value
			}
			detail.Parameters = append(detail.Parameters, ParameterDefinition{
				Name:        pd.Name,
				Type:        pd.Type,
				Description: pd.Description,
				Default:     def,
				Choices:     pd.Choices,
			})
		}
	}
	return detail, nil
}

// JobConfigXML fetches /job/{path}/config.xml.
func (o *Operations) JobConfigXML(ctx context.Context, locator string) (string, error) {
	job, err := ParseJobLocator(locator)
	if err != nil {
		return "", err
	}
	out, err := o.Client.GetText(ctx, ClassicJobPath(job.Path)+"/config.xml")
	if err != nil {
		if isStatus(err, 404) {
			return "", apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
		}
		return "", err
	}
	return out, nil
}

// SetJobEnabled enables or disables a job.
func (o *Operations) SetJobEnabled(ctx context.Context, locator string, enabled bool) error {
	job, err := ParseJobLocator(locator)
	if err != nil {
		return err
	}
	action := "/disable"
	if enabled {
		action = "/enable"
	}
	if _, err := o.Client.PostForm(ctx, ClassicJobPath(job.Path)+action, nil); err != nil {
		if isStatus(err, 404) {
			return apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
		}
		return err
	}
	return nil
}

// Trigger enqueues a build for a job, using /buildWithParameters when params is non-empty.
func (o *Operations) Trigger(ctx context.Context, locator string, params map[string]string) (*TriggerResult, error) {
	job, err := ParseJobLocator(locator)
	if err != nil {
		return nil, err
	}
	jp := ClassicJobPath(job.Path)
	var loc string
	if len(params) > 0 {
		form := url.Values{}
		for k, v := range params {
			form.Set(k, v)
		}
		loc, err = o.Client.PostForm(ctx, jp+"/buildWithParameters", form)
	} else {
		loc, err = o.Client.PostForm(ctx, jp+"/build", nil)
	}
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
		}
		return nil, err
	}
	res := &TriggerResult{
		Job:      job.Path,
		QueueURL: loc,
	}
	if m := queueItemIDRegex.FindStringSubmatch(loc); len(m) == 2 {
		if id, perr := strconv.Atoi(m[1]); perr == nil {
			res.QueueID = id
		}
	}
	return res, nil
}

// Queue lists all items currently in the Jenkins build queue.
func (o *Operations) Queue(ctx context.Context) ([]QueueItem, error) {
	const tree = "items[id,blocked,buildable,stuck,cancelled,why,inQueueSince,task[name,url,color],executable[number,url]]"
	data, err := o.Client.GetJSON(ctx, "/queue/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Items []QueueItem `json:"items"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid queue response: %v", err)
	}
	if payload.Items == nil {
		return []QueueItem{}, nil
	}
	return payload.Items, nil
}

// QueueItem fetches a single queue item by ID.
func (o *Operations) QueueItem(ctx context.Context, id int) (*QueueItem, error) {
	if id <= 0 {
		return nil, apperr.New(apperr.KindUsage, "Queue item ID must be a positive integer")
	}
	data, err := o.Client.GetJSON(ctx, fmt.Sprintf("/queue/item/%d/api/json", id))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Queue item not found: %d", id)
		}
		return nil, err
	}
	var item QueueItem
	if err := json.Unmarshal(data, &item); err != nil {
		return nil, validationError("invalid queue item response: %v", err)
	}
	return &item, nil
}

// CancelQueueItem cancels a queued build by queue item ID.
func (o *Operations) CancelQueueItem(ctx context.Context, id int) error {
	if id <= 0 {
		return apperr.New(apperr.KindUsage, "Queue item ID must be a positive integer")
	}
	_, err := o.Client.PostForm(ctx, fmt.Sprintf("/queue/cancelItem?id=%d", id), nil)
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "Queue item not found: %d", id)
	}
	return err
}

// WaitForQueueBuild waits until a queue item is assigned a build number, and
// optionally waits until that build finishes.
func (o *Operations) WaitForQueueBuild(ctx context.Context, queueID int, waitComplete bool, pollInterval time.Duration) (*BuildInfo, error) {
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}
	var execRef *BuildRef
	for {
		item, err := o.QueueItem(ctx, queueID)
		if err != nil {
			return nil, err
		}
		if item.Cancelled {
			return nil, apperr.New(apperr.KindNetwork, "Queue item %d was cancelled", queueID)
		}
		if item.Executable != nil && item.Executable.Number > 0 {
			execRef = item.Executable
			break
		}
		if err := sleepContext(ctx, pollInterval); err != nil {
			return nil, err
		}
	}
	info, err := o.BuildInfo(ctx, execRef.URL)
	if err != nil || !waitComplete {
		return info, err
	}
	for info.Building || info.Result == "" {
		if err := sleepContext(ctx, pollInterval); err != nil {
			return nil, err
		}
		info, err = o.BuildInfo(ctx, execRef.URL)
		if err != nil {
			return nil, err
		}
	}
	return info, nil
}

// BuildInfo fetches classic build details in a single lightweight HTTP request.
func (o *Operations) BuildInfo(ctx context.Context, locator string) (*BuildInfo, error) {
	info, err := ParseLocator(locator)
	if err != nil {
		return nil, err
	}
	const tree = "number,displayName,fullDisplayName,url,building,result,duration,estimatedDuration,timestamp,description,keepLog,artifacts[fileName,relativePath],actions[causes[shortDescription],parameters[name,value]]"
	data, err := o.Client.GetJSON(ctx, ClassicBuildPath(info)+"/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, buildNotFound(info)
		}
		return nil, err
	}
	var raw struct {
		Number            int        `json:"number"`
		DisplayName       string     `json:"displayName"`
		FullDisplayName   string     `json:"fullDisplayName"`
		URL               string     `json:"url"`
		Building          bool       `json:"building"`
		Result            string     `json:"result"`
		Duration          int64      `json:"duration"`
		EstimatedDuration int64      `json:"estimatedDuration"`
		Timestamp         int64      `json:"timestamp"`
		Description       string     `json:"description"`
		KeepLog           bool       `json:"keepLog"`
		Artifacts         []Artifact `json:"artifacts"`
		Actions           []struct {
			Causes []struct {
				ShortDescription string `json:"shortDescription"`
			} `json:"causes"`
			Parameters []BuildParameter `json:"parameters"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, validationError("invalid build info response: %v", err)
	}
	out := &BuildInfo{
		Number:            raw.Number,
		DisplayName:       raw.DisplayName,
		FullDisplayName:   raw.FullDisplayName,
		URL:               raw.URL,
		Building:          raw.Building,
		Result:            raw.Result,
		Duration:          raw.Duration,
		EstimatedDuration: raw.EstimatedDuration,
		Timestamp:         raw.Timestamp,
		Description:       raw.Description,
		KeepLog:           raw.KeepLog,
		Artifacts:         raw.Artifacts,
	}
	for _, act := range raw.Actions {
		for _, c := range act.Causes {
			if c.ShortDescription != "" {
				out.Causes = append(out.Causes, c.ShortDescription)
			}
		}
		if len(act.Parameters) > 0 {
			out.Parameters = append(out.Parameters, act.Parameters...)
		}
	}
	return out, nil
}

// SetBuildDescription updates a build's description.
func (o *Operations) SetBuildDescription(ctx context.Context, locator, desc string) error {
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	form := url.Values{"description": {desc}}
	if _, err := o.Client.PostForm(ctx, ClassicBuildPath(info)+"/submitDescription", form); err != nil {
		if isStatus(err, 404) {
			return buildNotFound(info)
		}
		return err
	}
	return nil
}

// ToggleKeepLog toggles the "keep this build forever" flag on a build.
func (o *Operations) ToggleKeepLog(ctx context.Context, locator string) error {
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	if _, err := o.Client.PostForm(ctx, ClassicBuildPath(info)+"/toggleLogKeep", nil); err != nil {
		if isStatus(err, 404) {
			return buildNotFound(info)
		}
		return err
	}
	return nil
}

// DownloadArtifact streams a single build artifact to w.
func (o *Operations) DownloadArtifact(ctx context.Context, locator, relPath string, w io.Writer) error {
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	trimmed := strings.TrimSpace(relPath)
	if trimmed == "" {
		return apperr.New(apperr.KindUsage, "Invalid artifact path %q", relPath)
	}
	for _, seg := range strings.Split(strings.ReplaceAll(trimmed, "\\", "/"), "/") {
		if seg == ".." {
			return apperr.New(apperr.KindUsage, "Invalid artifact path %q", relPath)
		}
	}
	clean := path.Clean("/" + trimmed)
	if clean == "/" {
		return apperr.New(apperr.KindUsage, "Invalid artifact path %q", relPath)
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	for i, p := range parts {
		parts[i] = encodeSegment(p)
	}
	apiPath := ClassicBuildPath(info) + "/artifact/" + strings.Join(parts, "/")
	err = o.Client.Stream(ctx, apiPath, "*/*", func(r io.Reader) error {
		_, err := io.Copy(w, r)
		return err
	})
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "Artifact not found: %s in %s/%d", relPath, info.Path, info.BuildNumber)
	}
	return err
}

// StreamBuildConsole streams classic /consoleText for an entire build.
func (o *Operations) StreamBuildConsole(ctx context.Context, locator string, w io.Writer) error {
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	err = o.Client.Stream(ctx, ClassicBuildPath(info)+"/consoleText", "text/plain", func(r io.Reader) error {
		_, err := io.Copy(w, r)
		return err
	})
	if isStatus(err, 404) {
		return buildNotFound(info)
	}
	return err
}

// ProgressiveConsole reads a chunk of classic progressive console output starting at byte offset start.
func (o *Operations) ProgressiveConsole(ctx context.Context, locator string, start int64) (*ProgressiveText, error) {
	info, err := ParseLocator(locator)
	if err != nil {
		return nil, err
	}
	if start < 0 {
		start = 0
	}
	apiPath := fmt.Sprintf("%s/logText/progressiveText?start=%d", ClassicBuildPath(info), start)
	raw, err := o.Client.DoRaw(ctx, http.MethodGet, apiPath, "", nil, "text/plain")
	if err != nil {
		return nil, err
	}
	if raw.Status == http.StatusNotFound {
		return nil, buildNotFound(info)
	}
	if raw.Status == http.StatusUnauthorized || raw.Status == http.StatusForbidden {
		return nil, &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication or permission error reading progressive console", StatusCode: raw.Status}
	}
	if raw.Status < 200 || raw.Status >= 300 {
		return nil, &apperr.Error{Kind: apperr.KindNetwork, Message: fmt.Sprintf("HTTP %d: %s", raw.Status, http.StatusText(raw.Status)), StatusCode: raw.Status}
	}
	nextStart := start + int64(len(raw.Body))
	if sz := strings.TrimSpace(raw.Headers.Get("X-Text-Size")); sz != "" {
		if n, perr := strconv.ParseInt(sz, 10, 64); perr == nil {
			nextStart = n
		}
	}
	more := strings.EqualFold(strings.TrimSpace(raw.Headers.Get("X-More-Data")), "true")
	return &ProgressiveText{
		Text:      string(raw.Body),
		NextStart: nextStart,
		MoreData:  more,
	}, nil
}

// TestReport fetches JUnit/xUnit test results from /testReport/api/json.
func (o *Operations) TestReport(ctx context.Context, locator string) (*TestReport, error) {
	info, err := ParseLocator(locator)
	if err != nil {
		return nil, err
	}
	const tree = "failCount,passCount,skipCount,duration,suites[name,duration,cases[className,name,status,duration,age,errorDetails,errorStackTrace]]"
	data, err := o.Client.GetJSON(ctx, ClassicBuildPath(info)+"/testReport/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "No test report found for build %s/%d", info.Path, info.BuildNumber)
		}
		return nil, err
	}
	var report TestReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, validationError("invalid test report response: %v", err)
	}
	if report.Suites == nil {
		report.Suites = []TestSuite{}
	}
	return &report, nil
}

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

// Agents lists Jenkins controller and agent nodes.
func (o *Operations) Agents(ctx context.Context) ([]AgentInfo, error) {
	const tree = "computer[displayName,offline,temporarilyOffline,offlineCauseReason,idle,numExecutors,assignedLabels[name]]"
	data, err := o.Client.GetJSON(ctx, "/computer/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Computer []struct {
			DisplayName        string `json:"displayName"`
			Offline            bool   `json:"offline"`
			TemporarilyOffline bool   `json:"temporarilyOffline"`
			OfflineCauseReason string `json:"offlineCauseReason"`
			Idle               bool   `json:"idle"`
			NumExecutors       int    `json:"numExecutors"`
			AssignedLabels     []struct {
				Name string `json:"name"`
			} `json:"assignedLabels"`
		} `json:"computer"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid computer response: %v", err)
	}
	out := make([]AgentInfo, 0, len(payload.Computer))
	for _, c := range payload.Computer {
		var labels []string
		for _, l := range c.AssignedLabels {
			if l.Name != "" {
				labels = append(labels, l.Name)
			}
		}
		out = append(out, AgentInfo{
			DisplayName:        c.DisplayName,
			Offline:            c.Offline,
			TemporarilyOffline: c.TemporarilyOffline,
			OfflineCauseReason: c.OfflineCauseReason,
			Idle:               c.Idle,
			NumExecutors:       c.NumExecutors,
			Labels:             labels,
		})
	}
	return out, nil
}

// ToggleAgentOffline toggles temporary offline status on a Jenkins node.
func (o *Operations) ToggleAgentOffline(ctx context.Context, name, message string) error {
	if strings.TrimSpace(name) == "" {
		return apperr.New(apperr.KindUsage, "Agent name is required")
	}
	apiPath := "/computer/" + encodeSegment(name) + "/toggleOffline"
	if message != "" {
		apiPath += "?offlineMessage=" + url.QueryEscape(message)
	}
	_, err := o.Client.PostForm(ctx, apiPath, nil)
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "Agent not found: %s", name)
	}
	return err
}

// Views lists top-level Jenkins views.
func (o *Operations) Views(ctx context.Context) ([]ViewInfo, error) {
	data, err := o.Client.GetJSON(ctx, "/api/json?tree="+url.QueryEscape("views[name,url,description]"))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Views []ViewInfo `json:"views"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid views response: %v", err)
	}
	if payload.Views == nil {
		return []ViewInfo{}, nil
	}
	return payload.Views, nil
}

// Plugins lists installed Jenkins plugins.
func (o *Operations) Plugins(ctx context.Context) ([]PluginInfo, error) {
	const tree = "plugins[shortName,longName,version,active,enabled,hasUpdate]"
	data, err := o.Client.GetJSON(ctx, "/pluginManager/api/json?depth=1&tree="+url.QueryEscape(tree))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Plugins []PluginInfo `json:"plugins"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid plugins response: %v", err)
	}
	if payload.Plugins == nil {
		return []PluginInfo{}, nil
	}
	return payload.Plugins, nil
}

// ServerInfo returns top-level Jenkins controller metadata and version.
func (o *Operations) ServerInfo(ctx context.Context) (*ServerInfo, error) {
	const tree = "mode,nodeDescription,description,numExecutors,quietingDown,useSecurity"
	raw, err := o.Client.DoRaw(ctx, http.MethodGet, "/api/json?tree="+url.QueryEscape(tree), "", nil, "application/json")
	if err != nil {
		return nil, err
	}
	if raw.Status == http.StatusUnauthorized || raw.Status == http.StatusForbidden {
		return nil, &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication failed", StatusCode: raw.Status}
	}
	if raw.Status < 200 || raw.Status >= 300 {
		return nil, &apperr.Error{Kind: apperr.KindNetwork, Message: fmt.Sprintf("HTTP %d: %s", raw.Status, http.StatusText(raw.Status)), StatusCode: raw.Status}
	}
	var info ServerInfo
	if err := json.Unmarshal(raw.Body, &info); err != nil {
		return nil, validationError("invalid server info response: %v", err)
	}
	info.Version = raw.Headers.Get("X-Jenkins")
	return &info, nil
}

// RawAPI executes an arbitrary authenticated request against Jenkins.
func (o *Operations) RawAPI(ctx context.Context, method, apiPath, contentType string, body []byte) (*RawResponse, error) {
	return o.Client.DoRaw(ctx, method, apiPath, contentType, body, "application/json, text/plain;q=0.9, */*;q=0.8")
}
