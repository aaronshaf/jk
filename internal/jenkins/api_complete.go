package jenkins

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
)

// WFAPINodeLogResponse is returned by /execution/node/{id}/wfapi/log.
type WFAPINodeLogResponse struct {
	NodeID     string `json:"nodeId"`
	NodeStatus string `json:"nodeStatus,omitempty"`
	Length     int64  `json:"length"`
	HasMore    bool   `json:"hasMore"`
	Text       string `json:"text"`
}

// LabelDetail describes a Jenkins agent label (/label/{name}/api/json).
type LabelDetail struct {
	Name           string     `json:"name"`
	Description    string     `json:"description,omitempty"`
	TotalExecutors int        `json:"totalExecutors"`
	BusyExecutors  int        `json:"busyExecutors"`
	IdleExecutors  int        `json:"idleExecutors"`
	Offline        bool       `json:"offline"`
	Nodes          []string   `json:"nodes,omitempty"`
	TiedJobs       []JobEntry `json:"tiedJobs,omitempty"`
}

// ViewDetail describes a single Jenkins view and its jobs.
type ViewDetail struct {
	Name        string     `json:"name"`
	URL         string     `json:"url"`
	Description string     `json:"description,omitempty"`
	Jobs        []JobEntry `json:"jobs"`
}

// UserInfo describes a Jenkins user (/me/api/json or /user/{id}/api/json).
type UserInfo struct {
	ID          string `json:"id"`
	FullName    string `json:"fullName"`
	AbsoluteURL string `json:"absoluteUrl,omitempty"`
	Description string `json:"description,omitempty"`
}

// LoadStat is one metric bucket from /overallLoad/api/json.
type LoadStat struct {
	Min  float64 `json:"min,omitempty"`
	Hour float64 `json:"hour,omitempty"`
	Sec  float64 `json:"sec10,omitempty"`
}

// OverallLoad represents Jenkins controller executor/queue load statistics.
type OverallLoad struct {
	BusyExecutors      map[string]any `json:"busyExecutors,omitempty"`
	TotalExecutors     map[string]any `json:"totalExecutors,omitempty"`
	AvailableExecutors map[string]any `json:"availableExecutors,omitempty"`
	QueueLength        map[string]any `json:"queueLength,omitempty"`
}

// CredentialSummary describes a credential entry without ever exposing secrets.
type CredentialSummary struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName,omitempty"`
	Description string `json:"description,omitempty"`
	TypeName    string `json:"typeName,omitempty"`
}

func (c *Client) postWithBody(ctx context.Context, path, contentType string, body []byte) (*RawResponse, error) {
	raw, err := c.DoRaw(ctx, http.MethodPost, path, contentType, body, "application/json, text/plain;q=0.9, */*;q=0.8")
	if err != nil {
		return nil, err
	}
	fullURL := c.baseURL + path
	if !strings.HasPrefix(path, "/") {
		fullURL = c.baseURL + "/" + path
	}
	if raw.Status >= 300 && raw.Status < 400 {
		loc := schemeHost.ReplaceAllString(raw.Location, "")
		if loginRedirect.MatchString(loc) {
			return nil, &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication failed: redirected to login page.", URL: fullURL, StatusCode: raw.Status}
		}
		if raw.Status != http.StatusFound && raw.Status != http.StatusSeeOther {
			return nil, &apperr.Error{Kind: apperr.KindNetwork, Message: fmt.Sprintf("Jenkins redirected (HTTP %d) to %s", raw.Status, raw.Location), URL: fullURL, StatusCode: raw.Status}
		}
		return raw, nil
	}
	if raw.Status == http.StatusUnauthorized {
		return nil, &apperr.Error{Kind: apperr.KindAuth, Message: "Authentication failed. Check your username and API token.", URL: fullURL, StatusCode: 401}
	}
	if raw.Status == http.StatusForbidden {
		return nil, &apperr.Error{Kind: apperr.KindAuth, Message: "Permission denied. Your API token may not have write access.", URL: fullURL, StatusCode: 403}
	}
	if raw.Status < 200 || raw.Status >= 300 {
		msg := fmt.Sprintf("HTTP %d: %s", raw.Status, http.StatusText(raw.Status))
		if detail := strings.TrimSpace(string(raw.Body)); detail != "" && len(detail) < 300 {
			msg += " (" + detail + ")"
		}
		return nil, &apperr.Error{Kind: apperr.KindNetwork, Message: msg, URL: fullURL, StatusCode: raw.Status}
	}
	return raw, nil
}

// --- Build lifecycle extensions ---

// DeleteBuild deletes a build via POST /doDelete.
func (o *Operations) DeleteBuild(ctx context.Context, locator string) error {
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	if _, err := o.Client.PostForm(ctx, ClassicBuildPath(info)+"/doDelete", nil); err != nil {
		if isStatus(err, 404) {
			return buildNotFound(info)
		}
		return err
	}
	return nil
}

// TermBuild terminates a stuck pipeline build via POST /term.
func (o *Operations) TermBuild(ctx context.Context, locator string) error {
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	if _, err := o.Client.PostForm(ctx, ClassicBuildPath(info)+"/term", nil); err != nil {
		if isStatus(err, 404) {
			return buildNotFound(info)
		}
		return err
	}
	return nil
}

// KillBuild force-kills a stuck pipeline build via POST /kill.
func (o *Operations) KillBuild(ctx context.Context, locator string) error {
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	if _, err := o.Client.PostForm(ctx, ClassicBuildPath(info)+"/kill", nil); err != nil {
		if isStatus(err, 404) {
			return buildNotFound(info)
		}
		return err
	}
	return nil
}

// --- Pipeline wfapi node log & parameterized input submit ---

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

// --- Job & Folder CRUD ---

// CreateJob creates a new Jenkins job/folder from config.xml at root or inside folderLocator.
func (o *Operations) CreateJob(ctx context.Context, folderLocator, name, configXML string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return apperr.New(apperr.KindUsage, "Job name is required")
	}
	if strings.TrimSpace(configXML) == "" {
		return apperr.New(apperr.KindUsage, "Job config XML is required")
	}
	prefix := ""
	if strings.TrimSpace(folderLocator) != "" {
		f, err := ParseJobLocator(folderLocator)
		if err != nil {
			return err
		}
		prefix = ClassicJobPath(f.Path)
	}
	apiPath := prefix + "/createItem?name=" + url.QueryEscape(name)
	_, err := o.Client.postWithBody(ctx, apiPath, "application/xml", []byte(configXML))
	return err
}

// CopyJob duplicates an existing job into a new name inside the same folder (or root).
func (o *Operations) CopyJob(ctx context.Context, folderLocator, name, fromName string) error {
	name = strings.TrimSpace(name)
	fromName = strings.TrimSpace(fromName)
	if name == "" || fromName == "" {
		return apperr.New(apperr.KindUsage, "Both new job name and source job name are required")
	}
	prefix := ""
	if strings.TrimSpace(folderLocator) != "" {
		f, err := ParseJobLocator(folderLocator)
		if err != nil {
			return err
		}
		prefix = ClassicJobPath(f.Path)
	}
	apiPath := fmt.Sprintf("%s/createItem?name=%s&mode=copy&from=%s", prefix, url.QueryEscape(name), url.QueryEscape(fromName))
	_, err := o.Client.PostForm(ctx, apiPath, nil)
	return err
}

// UpdateJobConfigXML replaces /job/{path}/config.xml.
func (o *Operations) UpdateJobConfigXML(ctx context.Context, locator, configXML string) error {
	job, err := ParseJobLocator(locator)
	if err != nil {
		return err
	}
	if strings.TrimSpace(configXML) == "" {
		return apperr.New(apperr.KindUsage, "Config XML cannot be empty")
	}
	if _, err := o.Client.postWithBody(ctx, ClassicJobPath(job.Path)+"/config.xml", "application/xml", []byte(configXML)); err != nil {
		if isStatus(err, 404) {
			return apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
		}
		return err
	}
	return nil
}

// RenameJob renames a job via POST /confirmRename?newName=...
func (o *Operations) RenameJob(ctx context.Context, locator, newName string) error {
	job, err := ParseJobLocator(locator)
	if err != nil {
		return err
	}
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return apperr.New(apperr.KindUsage, "New job name is required")
	}
	if _, err := o.Client.PostForm(ctx, ClassicJobPath(job.Path)+"/confirmRename?newName="+url.QueryEscape(newName), nil); err != nil {
		if isStatus(err, 404) {
			return apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
		}
		return err
	}
	return nil
}

// DeleteJob deletes a job or folder via POST /doDelete.
func (o *Operations) DeleteJob(ctx context.Context, locator string) error {
	job, err := ParseJobLocator(locator)
	if err != nil {
		return err
	}
	if _, err := o.Client.PostForm(ctx, ClassicJobPath(job.Path)+"/doDelete", nil); err != nil {
		if isStatus(err, 404) {
			return apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
		}
		return err
	}
	return nil
}

// --- Agents & Labels ---

func computerSegment(name string) string {
	n := strings.TrimSpace(name)
	if strings.EqualFold(n, "Built-In Node") || n == "master" || n == "built-in" {
		return "(built-in)"
	}
	return encodeSegment(n)
}

// AgentDetail fetches detailed metadata for a single agent node.
func (o *Operations) AgentDetail(ctx context.Context, name string) (*AgentInfo, error) {
	if strings.TrimSpace(name) == "" {
		return nil, apperr.New(apperr.KindUsage, "Agent name is required")
	}
	const tree = "displayName,offline,temporarilyOffline,offlineCauseReason,idle,numExecutors,assignedLabels[name]"
	data, err := o.Client.GetJSON(ctx, "/computer/"+computerSegment(name)+"/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Agent not found: %s", name)
		}
		return nil, err
	}
	var raw struct {
		DisplayName        string `json:"displayName"`
		Offline            bool   `json:"offline"`
		TemporarilyOffline bool   `json:"temporarilyOffline"`
		OfflineCauseReason string `json:"offlineCauseReason"`
		Idle               bool   `json:"idle"`
		NumExecutors       int    `json:"numExecutors"`
		AssignedLabels     []struct {
			Name string `json:"name"`
		} `json:"assignedLabels"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, validationError("invalid agent detail response: %v", err)
	}
	out := &AgentInfo{
		DisplayName:        raw.DisplayName,
		Offline:            raw.Offline,
		TemporarilyOffline: raw.TemporarilyOffline,
		OfflineCauseReason: raw.OfflineCauseReason,
		Idle:               raw.Idle,
		NumExecutors:       raw.NumExecutors,
	}
	for _, l := range raw.AssignedLabels {
		if l.Name != "" {
			out.Labels = append(out.Labels, l.Name)
		}
	}
	return out, nil
}

// AgentConfigXML fetches /computer/{name}/config.xml.
func (o *Operations) AgentConfigXML(ctx context.Context, name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", apperr.New(apperr.KindUsage, "Agent name is required")
	}
	out, err := o.Client.GetText(ctx, "/computer/"+computerSegment(name)+"/config.xml")
	if isStatus(err, 404) {
		return "", apperr.New(apperr.KindNotFound, "Agent not found: %s", name)
	}
	return out, err
}

// LaunchAgent triggers agent reconnect via POST /computer/{name}/launchSlaveAgent.
func (o *Operations) LaunchAgent(ctx context.Context, name string) error {
	if strings.TrimSpace(name) == "" {
		return apperr.New(apperr.KindUsage, "Agent name is required")
	}
	_, err := o.Client.PostForm(ctx, "/computer/"+computerSegment(name)+"/launchSlaveAgent", nil)
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "Agent not found: %s", name)
	}
	return err
}

// DeleteAgent deletes an agent node via POST /computer/{name}/doDelete.
func (o *Operations) DeleteAgent(ctx context.Context, name string) error {
	if strings.TrimSpace(name) == "" {
		return apperr.New(apperr.KindUsage, "Agent name is required")
	}
	_, err := o.Client.PostForm(ctx, "/computer/"+computerSegment(name)+"/doDelete", nil)
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "Agent not found: %s", name)
	}
	return err
}

// LabelDetail fetches /label/{label}/api/json.
func (o *Operations) LabelDetail(ctx context.Context, label string) (*LabelDetail, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return nil, apperr.New(apperr.KindUsage, "Label name is required")
	}
	const tree = "name,description,totalExecutors,busyExecutors,idleExecutors,offline,nodes[nodeName],tiedJobs[name,url,color]"
	data, err := o.Client.GetJSON(ctx, "/label/"+encodeSegment(label)+"/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Label not found: %s", label)
		}
		return nil, err
	}
	var raw struct {
		Name           string `json:"name"`
		Description    string `json:"description"`
		TotalExecutors int    `json:"totalExecutors"`
		BusyExecutors  int    `json:"busyExecutors"`
		IdleExecutors  int    `json:"idleExecutors"`
		Offline        bool   `json:"offline"`
		Nodes          []struct {
			NodeName string `json:"nodeName"`
		} `json:"nodes"`
		TiedJobs []JobEntry `json:"tiedJobs"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, validationError("invalid label detail response: %v", err)
	}
	out := &LabelDetail{
		Name:           raw.Name,
		Description:    raw.Description,
		TotalExecutors: raw.TotalExecutors,
		BusyExecutors:  raw.BusyExecutors,
		IdleExecutors:  raw.IdleExecutors,
		Offline:        raw.Offline,
		TiedJobs:       raw.TiedJobs,
	}
	for _, n := range raw.Nodes {
		name := n.NodeName
		if name == "" {
			name = "Built-In Node"
		}
		out.Nodes = append(out.Nodes, name)
	}
	return out, nil
}

// --- Views CRUD ---

// ViewDetail fetches /view/{name}/api/json.
func (o *Operations) ViewDetail(ctx context.Context, name string) (*ViewDetail, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, apperr.New(apperr.KindUsage, "View name is required")
	}
	const tree = "name,url,description,jobs[name,fullName,url,color,_class]"
	data, err := o.Client.GetJSON(ctx, "/view/"+encodeSegment(name)+"/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "View not found: %s", name)
		}
		return nil, err
	}
	var out ViewDetail
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, validationError("invalid view detail response: %v", err)
	}
	if out.Jobs == nil {
		out.Jobs = []JobEntry{}
	}
	return &out, nil
}

// CreateView creates a new ListView via POST /createView.
func (o *Operations) CreateView(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return apperr.New(apperr.KindUsage, "View name is required")
	}
	const listViewMode = "hudson.model.ListView"
	payload, _ := json.Marshal(map[string]string{
		"name": name,
		"mode": listViewMode,
	})
	form := url.Values{
		"name": {name},
		"mode": {listViewMode},
		"json": {string(payload)},
	}
	_, err := o.Client.PostForm(ctx, "/createView", form)
	return err
}

// AddJobToView adds a job to a view via POST /view/{view}/addJobToView?name={job}.
func (o *Operations) AddJobToView(ctx context.Context, viewName, jobName string) error {
	viewName = strings.TrimSpace(viewName)
	jobName = strings.TrimSpace(jobName)
	if viewName == "" || jobName == "" {
		return apperr.New(apperr.KindUsage, "View name and job name are required")
	}
	apiPath := fmt.Sprintf("/view/%s/addJobToView?name=%s", encodeSegment(viewName), url.QueryEscape(jobName))
	_, err := o.Client.PostForm(ctx, apiPath, nil)
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "View or job not found: %s / %s", viewName, jobName)
	}
	return err
}

// RemoveJobFromView removes a job from a view via POST /view/{view}/removeJobFromView?name={job}.
func (o *Operations) RemoveJobFromView(ctx context.Context, viewName, jobName string) error {
	viewName = strings.TrimSpace(viewName)
	jobName = strings.TrimSpace(jobName)
	if viewName == "" || jobName == "" {
		return apperr.New(apperr.KindUsage, "View name and job name are required")
	}
	apiPath := fmt.Sprintf("/view/%s/removeJobFromView?name=%s", encodeSegment(viewName), url.QueryEscape(jobName))
	_, err := o.Client.PostForm(ctx, apiPath, nil)
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "View or job not found: %s / %s", viewName, jobName)
	}
	return err
}

// DeleteView deletes a view via POST /view/{name}/doDelete.
func (o *Operations) DeleteView(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return apperr.New(apperr.KindUsage, "View name is required")
	}
	_, err := o.Client.PostForm(ctx, "/view/"+encodeSegment(name)+"/doDelete", nil)
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "View not found: %s", name)
	}
	return err
}

// --- Users & People ---

// CurrentUser fetches /me/api/json.
func (o *Operations) CurrentUser(ctx context.Context) (*UserInfo, error) {
	data, err := o.Client.GetJSON(ctx, "/me/api/json?tree="+url.QueryEscape("id,fullName,absoluteUrl,description"))
	if err != nil {
		return nil, err
	}
	var u UserInfo
	if err := json.Unmarshal(data, &u); err != nil {
		return nil, validationError("invalid current user response: %v", err)
	}
	return &u, nil
}

// UserDetail fetches /user/{id}/api/json.
func (o *Operations) UserDetail(ctx context.Context, id string) (*UserInfo, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, apperr.New(apperr.KindUsage, "User ID is required")
	}
	data, err := o.Client.GetJSON(ctx, "/user/"+encodeSegment(id)+"/api/json?tree="+url.QueryEscape("id,fullName,absoluteUrl,description"))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "User not found: %s", id)
		}
		return nil, err
	}
	var u UserInfo
	if err := json.Unmarshal(data, &u); err != nil {
		return nil, validationError("invalid user detail response: %v", err)
	}
	return &u, nil
}

// People lists known Jenkins users via /asynchPeople/api/json (falling back to
// /people/api/json or /me/api/json on newer Jenkins where asynchPeople is disabled).
func (o *Operations) People(ctx context.Context) ([]UserInfo, error) {
	const tree = "users[user[id,fullName,absoluteUrl,description]]"
	var data []byte
	var err error
	for _, ep := range []string{"/asynchPeople/api/json?tree=", "/people/api/json?tree="} {
		data, err = o.Client.GetJSON(ctx, ep+url.QueryEscape(tree))
		if err == nil {
			break
		}
		if !isStatus(err, 404) {
			return nil, err
		}
	}
	if err != nil && isStatus(err, 404) {
		me, meErr := o.CurrentUser(ctx)
		if meErr != nil {
			return nil, err
		}
		return []UserInfo{*me}, nil
	}
	var payload struct {
		Users []struct {
			User UserInfo `json:"user"`
		} `json:"users"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid people response: %v", err)
	}
	out := make([]UserInfo, 0, len(payload.Users))
	for _, entry := range payload.Users {
		if entry.User.ID != "" || entry.User.FullName != "" {
			out = append(out, entry.User)
		}
	}
	return out, nil
}

// --- System, Load, Plugins & Credentials ---

// OverallLoad fetches /overallLoad/api/json?depth=1.
func (o *Operations) OverallLoad(ctx context.Context) (*OverallLoad, error) {
	data, err := o.Client.GetJSON(ctx, "/overallLoad/api/json?depth=1")
	if err != nil {
		return nil, err
	}
	var out OverallLoad
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, validationError("invalid overallLoad response: %v", err)
	}
	return &out, nil
}

// QuietDown puts Jenkins into quiet-down mode (no new builds start).
func (o *Operations) QuietDown(ctx context.Context, reason string) error {
	apiPath := "/quietDown"
	if strings.TrimSpace(reason) != "" {
		apiPath += "?reason=" + url.QueryEscape(reason)
	}
	_, err := o.Client.PostForm(ctx, apiPath, nil)
	return err
}

// CancelQuietDown exits quiet-down mode.
func (o *Operations) CancelQuietDown(ctx context.Context) error {
	_, err := o.Client.PostForm(ctx, "/cancelQuietDown", nil)
	return err
}

// SafeRestart triggers a safe restart via POST /safeRestart.
func (o *Operations) SafeRestart(ctx context.Context) error {
	_, err := o.Client.PostForm(ctx, "/safeRestart", nil)
	return err
}

// InstallPlugin requests plugin installation via /pluginManager/installNecessaryPlugins.
func (o *Operations) InstallPlugin(ctx context.Context, shortName, version string) error {
	shortName = strings.TrimSpace(shortName)
	if shortName == "" {
		return apperr.New(apperr.KindUsage, "Plugin short name is required")
	}
	if strings.TrimSpace(version) == "" {
		version = "latest"
	}
	body := fmt.Sprintf(`<jenkins><install plugin="%s@%s" /></jenkins>`, shortName, version)
	_, err := o.Client.postWithBody(ctx, "/pluginManager/installNecessaryPlugins", "application/xml", []byte(body))
	return err
}

// Credentials lists system-store credential metadata (never secret values).
func (o *Operations) Credentials(ctx context.Context) ([]CredentialSummary, error) {
	const tree = "credentials[id,displayName,description,typeName]"
	data, err := o.Client.GetJSON(ctx, "/credentials/store/system/domain/_/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Credentials plugin API not available on this Jenkins")
		}
		return nil, err
	}
	var payload struct {
		Credentials []CredentialSummary `json:"credentials"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid credentials response: %v", err)
	}
	if payload.Credentials == nil {
		return []CredentialSummary{}, nil
	}
	return payload.Credentials, nil
}
