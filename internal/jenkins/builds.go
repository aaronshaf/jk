package jenkins

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
)

// ClassicBuildPath returns /job/a/job/b/42 for a PipelineInfo.
func ClassicBuildPath(info PipelineInfo) string {
	return fmt.Sprintf("/%s/%d", classicPath(info), info.BuildNumber)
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

// ChangeSetItem describes one SCM commit attached to a build.
type ChangeSetItem struct {
	CommitID      string   `json:"commitId"`
	Message       string   `json:"msg"`
	Author        string   `json:"author,omitempty"`
	AffectedPaths []string `json:"affectedPaths,omitempty"`
}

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

// BuildRef is a lightweight reference to a specific build number and URL.
type BuildRef struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
}

// Artifact is a file archived by a build.
type Artifact struct {
	FileName     string `json:"fileName"`
	RelativePath string `json:"relativePath"`
}

// BuildParameter is a parameter value used in a build.
type BuildParameter struct {
	Name  string `json:"name"`
	Value any    `json:"value,omitempty"`
}

// BuildInfo is the classic Jenkins build detail (/api/json).
type BuildInfo struct {
	Number            int              `json:"number"`
	DisplayName       string           `json:"displayName,omitempty"`
	FullDisplayName   string           `json:"fullDisplayName,omitempty"`
	URL               string           `json:"url"`
	Building          bool             `json:"building"`
	Result            string           `json:"result,omitempty"`
	Duration          int64            `json:"duration"`
	EstimatedDuration int64            `json:"estimatedDuration,omitempty"`
	Timestamp         int64            `json:"timestamp"`
	Description       string           `json:"description,omitempty"`
	KeepLog           bool             `json:"keepLog"`
	Artifacts         []Artifact       `json:"artifacts,omitempty"`
	Causes            []string         `json:"causes,omitempty"`
	Parameters        []BuildParameter `json:"parameters,omitempty"`
}

// ProgressiveText is one chunk from /logText/progressiveText.
type ProgressiveText struct {
	Text      string `json:"text"`
	NextStart int64  `json:"nextStart"`
	MoreData  bool   `json:"moreData"`
}

// TestCase is a single JUnit/xUnit test result.
type TestCase struct {
	ClassName       string  `json:"className"`
	Name            string  `json:"name"`
	Status          string  `json:"status"`
	Duration        float64 `json:"duration"`
	Age             int     `json:"age"`
	ErrorDetails    string  `json:"errorDetails,omitempty"`
	ErrorStackTrace string  `json:"errorStackTrace,omitempty"`
}

// TestSuite is a JUnit/xUnit test suite.
type TestSuite struct {
	Name     string     `json:"name"`
	Duration float64    `json:"duration"`
	Cases    []TestCase `json:"cases"`
}

// TestReport is the Jenkins /testReport/api/json payload.
type TestReport struct {
	FailCount int         `json:"failCount"`
	PassCount int         `json:"passCount"`
	SkipCount int         `json:"skipCount"`
	Duration  float64     `json:"duration"`
	Suites    []TestSuite `json:"suites"`
}
