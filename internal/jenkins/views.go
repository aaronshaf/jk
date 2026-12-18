package jenkins

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
)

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

// ViewDetail describes a single Jenkins view and its jobs.
type ViewDetail struct {
	Name        string     `json:"name"`
	URL         string     `json:"url"`
	Description string     `json:"description,omitempty"`
	Jobs        []JobEntry `json:"jobs"`
}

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

// ViewInfo describes a Jenkins view (/api/json?tree=views[...]).
type ViewInfo struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}
