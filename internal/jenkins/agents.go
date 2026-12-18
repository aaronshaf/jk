package jenkins

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
)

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

// AgentInfo describes a Jenkins controller/agent node (/computer/api/json).
type AgentInfo struct {
	DisplayName        string   `json:"displayName"`
	Offline            bool     `json:"offline"`
	TemporarilyOffline bool     `json:"temporarilyOffline"`
	OfflineCauseReason string   `json:"offlineCauseReason,omitempty"`
	Idle               bool     `json:"idle"`
	NumExecutors       int      `json:"numExecutors"`
	Labels             []string `json:"labels,omitempty"`
}
