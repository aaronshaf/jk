package jenkins

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
)

// ChangeSetItem describes one SCM commit attached to a build.
type ChangeSetItem struct {
	CommitID      string   `json:"commitId"`
	Message       string   `json:"msg"`
	Author        string   `json:"author,omitempty"`
	AffectedPaths []string `json:"affectedPaths,omitempty"`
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

// CredentialDomain describes a credentials domain under the system store.
type CredentialDomain struct {
	URLName     string `json:"urlName"`
	DisplayName string `json:"displayName,omitempty"`
	Description string `json:"description,omitempty"`
}

// FingerprintInfo describes a Jenkins artifact fingerprint (/fingerprint/{md5}/api/json).
type FingerprintInfo struct {
	FileName string `json:"fileName"`
	Hash     string `json:"hash"`
	Original *struct {
		Name   string `json:"name"`
		Number int    `json:"number"`
	} `json:"original,omitempty"`
	Usages []struct {
		Name string `json:"name"`
	} `json:"usages,omitempty"`
}

// --- Pipeline wfapi completeness (Blue-Ocean-free) ---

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

// --- Build extras: changesets, archive.zip, lastBuildNumber ---

// BuildChanges fetches SCM changesets for a build.
func (o *Operations) BuildChanges(ctx context.Context, locator string) ([]ChangeSetItem, error) {
	info, err := ParseLocator(locator)
	if err != nil {
		return nil, err
	}
	const tree = "changeSets[items[commitId,msg,author[fullName],affectedPaths]],changeSet[items[commitId,msg,author[fullName],affectedPaths]]"
	data, err := o.Client.GetJSON(ctx, ClassicBuildPath(info)+"/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, buildNotFound(info)
		}
		return nil, err
	}
	type rawItem struct {
		CommitID string `json:"commitId"`
		Msg      string `json:"msg"`
		Author   *struct {
			FullName string `json:"fullName"`
		} `json:"author"`
		AffectedPaths []string `json:"affectedPaths"`
	}
	var payload struct {
		ChangeSets []struct {
			Items []rawItem `json:"items"`
		} `json:"changeSets"`
		ChangeSet *struct {
			Items []rawItem `json:"items"`
		} `json:"changeSet"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid build changes response: %v", err)
	}
	out := []ChangeSetItem{}
	add := func(items []rawItem) {
		for _, it := range items {
			author := ""
			if it.Author != nil {
				author = it.Author.FullName
			}
			out = append(out, ChangeSetItem{
				CommitID:      it.CommitID,
				Message:       it.Msg,
				Author:        author,
				AffectedPaths: it.AffectedPaths,
			})
		}
	}
	for _, cs := range payload.ChangeSets {
		add(cs.Items)
	}
	if payload.ChangeSet != nil && len(out) == 0 {
		add(payload.ChangeSet.Items)
	}
	return out, nil
}

// DownloadArtifactsZip streams /artifact/*zip*/archive.zip to w.
func (o *Operations) DownloadArtifactsZip(ctx context.Context, locator string, w io.Writer) error {
	info, err := ParseLocator(locator)
	if err != nil {
		return err
	}
	err = o.Client.Stream(ctx, ClassicBuildPath(info)+"/artifact/*zip*/archive.zip", "application/zip, */*", func(r io.Reader) error {
		_, err := io.Copy(w, r)
		return err
	})
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "No artifacts archive found for build %s/%d", info.Path, info.BuildNumber)
	}
	return err
}

var validBuildAliases = map[string]bool{
	"lastBuild":           true,
	"lastSuccessfulBuild": true,
	"lastFailedBuild":     true,
	"lastCompletedBuild":  true,
	"lastStableBuild":     true,
	"lastUnstableBuild":   true,
}

// BuildNumberAlias resolves a job permalink (e.g. lastBuild, lastSuccessfulBuild) to its integer build number.
func (o *Operations) BuildNumberAlias(ctx context.Context, jobLocator, alias string) (int, error) {
	if alias == "" {
		alias = "lastBuild"
	}
	if !validBuildAliases[alias] {
		return 0, apperr.New(apperr.KindUsage, "Invalid build alias %q", alias)
	}
	job, err := ParseJobLocator(jobLocator)
	if err != nil {
		return 0, err
	}
	txt, err := o.Client.GetText(ctx, fmt.Sprintf("%s/%s/buildNumber", ClassicJobPath(job.Path), alias))
	if err != nil {
		if isStatus(err, 404) {
			return 0, apperr.New(apperr.KindNotFound, "No %s found for job %s", alias, job.Path)
		}
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(txt))
	if err != nil {
		return 0, validationError("invalid buildNumber %q: %v", strings.TrimSpace(txt), err)
	}
	return n, nil
}

// --- Job / Folder extras: CreateFolder, SetJobDescription, WipeOutWorkspace, Scan ---

const defaultFolderXML = `<?xml version="1.0" encoding="UTF-8"?><com.cloudbees.hudson.plugins.folder.Folder><description/></com.cloudbees.hudson.plugins.folder.Folder>`

// CreateFolder creates a CloudBees Folder at root or inside parentLocator.
func (o *Operations) CreateFolder(ctx context.Context, parentLocator, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return apperr.New(apperr.KindUsage, "Folder name is required")
	}
	return o.CreateJob(ctx, parentLocator, name, defaultFolderXML)
}

// SetJobDescription updates a job or folder description via POST /description.
func (o *Operations) SetJobDescription(ctx context.Context, locator, desc string) error {
	job, err := ParseJobLocator(locator)
	if err != nil {
		return err
	}
	if _, err := o.Client.PostForm(ctx, ClassicJobPath(job.Path)+"/description", url.Values{"description": {desc}}); err != nil {
		if isStatus(err, 404) {
			return apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
		}
		return err
	}
	return nil
}

// WipeOutWorkspace wipes a job's workspace via POST /doWipeOutWorkspace.
func (o *Operations) WipeOutWorkspace(ctx context.Context, locator string) error {
	job, err := ParseJobLocator(locator)
	if err != nil {
		return err
	}
	if _, err := o.Client.PostForm(ctx, ClassicJobPath(job.Path)+"/doWipeOutWorkspace", nil); err != nil {
		if isStatus(err, 404) {
			return apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
		}
		return err
	}
	return nil
}

// ScanJob triggers a multibranch/organization folder scan via POST /build?delay=0sec.
func (o *Operations) ScanJob(ctx context.Context, locator string) error {
	job, err := ParseJobLocator(locator)
	if err != nil {
		return err
	}
	if _, err := o.Client.PostForm(ctx, ClassicJobPath(job.Path)+"/build?delay=0sec", nil); err != nil {
		if isStatus(err, 404) {
			return apperr.New(apperr.KindNotFound, "Job not found: %s", job.Path)
		}
		return err
	}
	return nil
}

// --- Agent extras: UpdateAgentConfigXML, AgentLog ---

// UpdateAgentConfigXML replaces /computer/{name}/config.xml.
func (o *Operations) UpdateAgentConfigXML(ctx context.Context, name, configXML string) error {
	if strings.TrimSpace(name) == "" {
		return apperr.New(apperr.KindUsage, "Agent name is required")
	}
	if strings.TrimSpace(configXML) == "" {
		return apperr.New(apperr.KindUsage, "Agent config XML cannot be empty")
	}
	_, err := o.Client.postWithBody(ctx, "/computer/"+computerSegment(name)+"/config.xml", "application/xml", []byte(configXML))
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "Agent not found: %s", name)
	}
	return err
}

// AgentLog fetches /computer/{name}/logText/progressiveText?start=0.
func (o *Operations) AgentLog(ctx context.Context, name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", apperr.New(apperr.KindUsage, "Agent name is required")
	}
	out, err := o.Client.GetText(ctx, "/computer/"+computerSegment(name)+"/logText/progressiveText?start=0")
	if isStatus(err, 404) {
		return "", apperr.New(apperr.KindNotFound, "Agent not found: %s", name)
	}
	return out, err
}

// --- View XML extras ---

// ViewConfigXML fetches /view/{name}/config.xml.
func (o *Operations) ViewConfigXML(ctx context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", apperr.New(apperr.KindUsage, "View name is required")
	}
	out, err := o.Client.GetText(ctx, "/view/"+encodeSegment(name)+"/config.xml")
	if isStatus(err, 404) {
		return "", apperr.New(apperr.KindNotFound, "View not found: %s", name)
	}
	return out, err
}

// UpdateViewConfigXML replaces /view/{name}/config.xml.
func (o *Operations) UpdateViewConfigXML(ctx context.Context, name, configXML string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return apperr.New(apperr.KindUsage, "View name is required")
	}
	if strings.TrimSpace(configXML) == "" {
		return apperr.New(apperr.KindUsage, "View config XML cannot be empty")
	}
	_, err := o.Client.postWithBody(ctx, "/view/"+encodeSegment(name)+"/config.xml", "application/xml", []byte(configXML))
	if isStatus(err, 404) {
		return apperr.New(apperr.KindNotFound, "View not found: %s", name)
	}
	return err
}

// --- System extras: Restart, ReloadConfig, ScriptConsole, Fingerprint, CredentialDomains ---

// Restart triggers an immediate restart via POST /restart.
func (o *Operations) Restart(ctx context.Context) error {
	_, err := o.Client.PostForm(ctx, "/restart", nil)
	return err
}

// ReloadConfig reloads Jenkins configuration from disk via POST /reload.
func (o *Operations) ReloadConfig(ctx context.Context) error {
	_, err := o.Client.PostForm(ctx, "/reload", nil)
	return err
}

// ScriptConsole executes a Groovy script on the Jenkins controller via POST /scriptText (admin only).
func (o *Operations) ScriptConsole(ctx context.Context, script string) (string, error) {
	if strings.TrimSpace(script) == "" {
		return "", apperr.New(apperr.KindUsage, "Groovy script cannot be empty")
	}
	form := url.Values{"script": {script}}
	raw, err := o.Client.postWithBody(ctx, "/scriptText", "application/x-www-form-urlencoded", []byte(form.Encode()))
	if err != nil {
		return "", err
	}
	return string(raw.Body), nil
}

// Fingerprint fetches artifact fingerprint metadata via /fingerprint/{md5}/api/json.
func (o *Operations) Fingerprint(ctx context.Context, md5 string) (*FingerprintInfo, error) {
	md5 = strings.TrimSpace(md5)
	if md5 == "" {
		return nil, apperr.New(apperr.KindUsage, "Fingerprint MD5 hash is required")
	}
	data, err := o.Client.GetJSON(ctx, "/fingerprint/"+encodeSegment(md5)+"/api/json")
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Fingerprint not found: %s", md5)
		}
		return nil, err
	}
	var out FingerprintInfo
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, validationError("invalid fingerprint response: %v", err)
	}
	return &out, nil
}

// CredentialDomains lists domains under the system credentials store.
func (o *Operations) CredentialDomains(ctx context.Context) ([]CredentialDomain, error) {
	const tree = "domains[urlName,displayName,description]"
	data, err := o.Client.GetJSON(ctx, "/credentials/store/system/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, apperr.New(apperr.KindNotFound, "Credentials plugin API not available on this Jenkins")
		}
		return nil, err
	}
	var payload struct {
		Domains map[string]CredentialDomain `json:"domains"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, validationError("invalid credential domains response: %v", err)
	}
	out := make([]CredentialDomain, 0, len(payload.Domains))
	for k, d := range payload.Domains {
		if d.URLName == "" {
			d.URLName = k
		}
		out = append(out, d)
	}
	return out, nil
}
