package jenkins

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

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

// Jobs lists jobs/folders at the root (folderLocator == "") or inside a folder.
func (o *Operations) Jobs(ctx context.Context, folderLocator string) ([]JobEntry, error) {
	jobs, _, err := o.JobsPage(ctx, folderLocator, 0, 0)
	return jobs, err
}

// JobsPage lists jobs and folders starting at offset. A limit of 0 returns
// everything from offset on. more is true when further entries exist. Jenkins
// applies the range server side, so large controllers are not read in full.
func (o *Operations) JobsPage(ctx context.Context, folderLocator string, offset, limit int) (jobs []JobEntry, more bool, err error) {
	if offset < 0 || limit < 0 {
		return nil, false, validationError("offset and limit must not be negative")
	}
	prefix := ""
	if strings.TrimSpace(folderLocator) != "" {
		job, err := ParseJobLocator(folderLocator)
		if err != nil {
			return nil, false, err
		}
		prefix = ClassicJobPath(job.Path)
	}
	tree := "jobs[name,fullName,url,color,_class,description]"
	if limit > 0 {
		// Ask for one extra entry to learn whether another page exists.
		tree += fmt.Sprintf("{%d,%d}", offset, offset+limit+1)
	}
	data, err := o.Client.GetJSON(ctx, prefix+"/api/json?tree="+url.QueryEscape(tree))
	if err != nil {
		if isStatus(err, 404) {
			return nil, false, apperr.New(apperr.KindNotFound, "Folder not found: %s", folderLocator)
		}
		return nil, false, err
	}
	var payload struct {
		Jobs []JobEntry `json:"jobs"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, false, validationError("invalid jobs response: %v", err)
	}
	jobs = payload.Jobs
	if limit == 0 {
		if offset >= len(jobs) {
			return []JobEntry{}, false, nil
		}
		return jobs[offset:], false, nil
	}
	if more = len(jobs) > limit; more {
		jobs = jobs[:limit]
	}
	if jobs == nil {
		jobs = []JobEntry{}
	}
	return jobs, more, nil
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

// JobEntry describes one job or folder in a Jenkins job listing.
type JobEntry struct {
	Name        string `json:"name"`
	FullName    string `json:"fullName,omitempty"`
	URL         string `json:"url"`
	Color       string `json:"color,omitempty"`
	Class       string `json:"_class,omitempty"`
	Description string `json:"description,omitempty"`
}

// ParameterDefinition describes a configured build parameter on a job.
type ParameterDefinition struct {
	Name        string   `json:"name"`
	Type        string   `json:"type,omitempty"`
	Description string   `json:"description,omitempty"`
	Default     any      `json:"default,omitempty"`
	Choices     []string `json:"choices,omitempty"`
}

// JobDetail is the classic Jenkins metadata for a job or pipeline.
type JobDetail struct {
	Name                string                `json:"name"`
	FullName            string                `json:"fullName,omitempty"`
	URL                 string                `json:"url"`
	Description         string                `json:"description,omitempty"`
	Buildable           bool                  `json:"buildable"`
	Color               string                `json:"color,omitempty"`
	InQueue             bool                  `json:"inQueue"`
	NextBuildNumber     int                   `json:"nextBuildNumber,omitempty"`
	LastBuild           *BuildRef             `json:"lastBuild,omitempty"`
	LastSuccessfulBuild *BuildRef             `json:"lastSuccessfulBuild,omitempty"`
	LastFailedBuild     *BuildRef             `json:"lastFailedBuild,omitempty"`
	Parameters          []ParameterDefinition `json:"parameters,omitempty"`
}

// TriggerResult is returned when a new build is enqueued.
type TriggerResult struct {
	Job         string `json:"job"`
	QueueID     int    `json:"queueId,omitempty"`
	QueueURL    string `json:"queueUrl,omitempty"`
	BuildNumber int    `json:"buildNumber,omitempty"`
	BuildURL    string `json:"buildUrl,omitempty"`
	Result      string `json:"result,omitempty"`
}
