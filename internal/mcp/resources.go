package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

type resourceDef struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type resourceTemplateDef struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type promptArgDef struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type promptDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Arguments   []promptArgDef `json:"arguments,omitempty"`
}

func staticResources() []resourceDef {
	return []resourceDef{
		{URI: "jenkins://server", Name: "Jenkins Server Info", Description: "Jenkins version, mode, and executor count", MimeType: "application/json"},
		{URI: "jenkins://jobs", Name: "Root Jobs", Description: "Top-level Jenkins jobs and folders", MimeType: "application/json"},
		{URI: "jenkins://queue", Name: "Build Queue", Description: "Current Jenkins build queue items", MimeType: "application/json"},
		{URI: "jenkins://agents", Name: "Jenkins Agents", Description: "Controller and agent nodes", MimeType: "application/json"},
		{URI: "jenkins://views", Name: "Jenkins Views", Description: "Top-level Jenkins views", MimeType: "application/json"},
		{URI: "jenkins://users", Name: "Jenkins Users", Description: "Known Jenkins users", MimeType: "application/json"},
		{URI: "jenkins://load", Name: "Controller Load", Description: "Overall executor and queue load statistics", MimeType: "application/json"},
		{URI: "jenkins://credentials", Name: "System Credentials Metadata", Description: "Credential IDs and types (never secrets)", MimeType: "application/json"},
		{URI: "jenkins://profiles", Name: "Configured Profiles", Description: "Named profiles in ~/.config/jk/config.json", MimeType: "application/json"},
		{URI: "jenkins://schema/types.d.ts", Name: "MCP Code Mode TypeScript Declarations", Description: "TypeScript declarations for jk MCP tools", MimeType: "text/plain"},
		{URI: "jenkins://schema/tools.json", Name: "MCP Tool & Event Catalog", Description: "Machine-readable catalog of jk MCP tools and SEP-3415 event types", MimeType: "application/json"},
		{URI: "jenkins://schema/cli.json", Name: "CLI JSON Output Schema", Description: "JSON Schema for jk CLI --json outputs", MimeType: "application/json"},
	}
}

func resourceTemplates() []resourceTemplateDef {
	return []resourceTemplateDef{
		{URITemplate: "jenkins://builds/{job}/{number}", Name: "Build Info", Description: "Classic build info for a job build", MimeType: "application/json"},
		{URITemplate: "jenkins://builds/{job}/{number}/failures", Name: "Build Failures", Description: "Recursive failure report for a build", MimeType: "application/json"},
		{URITemplate: "jenkins://builds/{job}/{number}/tests", Name: "Test Report", Description: "JUnit/xUnit test report for a build", MimeType: "application/json"},
		{URITemplate: "jenkins://builds/{job}/{number}/stages", Name: "Pipeline Stages", Description: "wfapi stage summary for a build", MimeType: "application/json"},
		{URITemplate: "jenkins://builds/{job}/{number}/changes", Name: "Build Changesets", Description: "SCM commits in a build", MimeType: "application/json"},
		{URITemplate: "jenkins://jobs/{job}", Name: "Job Detail", Description: "Job metadata and parameters", MimeType: "application/json"},
	}
}

func registeredPrompts() []promptDef {
	return []promptDef{
		{
			Name:        "diagnose-failure",
			Description: "Investigate a failing Jenkins build using recursive failures, smart console logs, and JUnit test reports.",
			Arguments: []promptArgDef{
				{Name: "build", Description: "Build URL or pipeline locator", Required: true},
			},
		},
		{
			Name:        "triage-job",
			Description: "Summarize recent build health and failure patterns for a Jenkins job.",
			Arguments: []promptArgDef{
				{Name: "job", Description: "Job URL or pipeline locator", Required: true},
			},
		},
		{
			Name:        "monitor-build",
			Description: "Watch a running Jenkins build via MCP events until completion or manual approval.",
			Arguments: []promptArgDef{
				{Name: "build", Description: "Build URL or pipeline locator", Required: true},
			},
		},
	}
}

func (s *Server) readResource(ctx context.Context, rawURI string) (mimeType, text string, err error) {
	u, err := url.Parse(strings.TrimSpace(rawURI))
	if err != nil || u.Scheme != "jenkins" {
		return "", "", fmt.Errorf("unsupported resource URI %q", rawURI)
	}
	profile := strings.TrimSpace(u.Query().Get("profile"))

	switch u.Host + u.Path {
	case "server":
		return s.runResourceJSON(ctx, []string{"server", "--json"}, profile)
	case "jobs":
		return s.runResourceJSON(ctx, []string{"jobs", "--json"}, profile)
	case "queue":
		return s.runResourceJSON(ctx, []string{"queue", "--json"}, profile)
	case "agents":
		return s.runResourceJSON(ctx, []string{"agents", "--json"}, profile)
	case "views":
		return s.runResourceJSON(ctx, []string{"views", "--json"}, profile)
	case "users":
		return s.runResourceJSON(ctx, []string{"users", "--json"}, profile)
	case "load":
		return s.runResourceJSON(ctx, []string{"system", "--load", "--json"}, profile)
	case "credentials":
		return s.runResourceJSON(ctx, []string{"credentials", "--json"}, profile)
	case "profiles":
		return s.runResourceJSON(ctx, []string{"profiles", "--json"}, profile)
	case "schema/types.d.ts":
		return "text/plain", s.codeModeTypes(), nil
	case "schema/tools.json":
		catalog := map[string]any{
			"tools":      s.visibleTools(),
			"eventTypes": s.events.specs,
		}
		b, _ := json.MarshalIndent(catalog, "", "  ")
		return "application/json", string(b), nil
	case "schema/cli.json":
		return s.runResourceJSON(ctx, []string{"schema"}, profile)
	}

	if u.Host == "builds" {
		trimmed := strings.Trim(u.Path, "/")
		parts := strings.Split(trimmed, "/")
		if len(parts) < 2 {
			return "", "", fmt.Errorf("invalid build resource URI %q", rawURI)
		}
		suffix := ""
		if last := parts[len(parts)-1]; last == "failures" || last == "tests" || last == "stages" || last == "changes" {
			suffix = last
			parts = parts[:len(parts)-1]
		}
		if len(parts) < 2 {
			return "", "", fmt.Errorf("invalid build resource URI %q", rawURI)
		}
		buildNum := parts[len(parts)-1]
		jobPath := strings.Join(parts[:len(parts)-1], "/")
		locator := "pipelines/" + jobPath + "/" + buildNum
		switch suffix {
		case "":
			return s.runResourceJSON(ctx, []string{"build", "--info", "--json", locator}, profile)
		case "failures":
			return s.runResourceJSON(ctx, []string{"failures", "--smart", "--json", locator}, profile)
		case "tests":
			return s.runResourceJSON(ctx, []string{"tests", "--json", locator}, profile)
		case "stages":
			return s.runResourceJSON(ctx, []string{"stages", "--json", locator}, profile)
		case "changes":
			return s.runResourceJSON(ctx, []string{"changes", "--json", locator}, profile)
		}
	}
	if u.Host == "jobs" {
		jobPath := strings.Trim(u.Path, "/")
		if jobPath != "" {
			return s.runResourceJSON(ctx, []string{"job", "--json", "pipelines/" + jobPath}, profile)
		}
	}
	return "", "", fmt.Errorf("resource not found: %s", rawURI)
}

func (s *Server) runResourceJSON(ctx context.Context, args []string, profile string) (string, string, error) {
	stdout, stderr, code := s.run(ctx, args, "", profile)
	if code != 0 && code != 1 {
		return "", "", fmt.Errorf("%s", strings.TrimSpace(stderr))
	}
	return "application/json", strings.TrimSpace(stdout), nil
}

func (s *Server) codeModeTypes() string {
	var b strings.Builder
	b.WriteString("declare namespace jenkins {\n")
	for _, t := range s.visibleTools() {
		fn := strings.TrimPrefix(t.Name, "jenkins_")
		b.WriteString(fmt.Sprintf("  /** %s */\n", t.Description))
		b.WriteString(fmt.Sprintf("  function %s(args: Record<string, unknown>): Promise<unknown>;\n", fn))
	}
	b.WriteString("}\n")
	return b.String()
}

func getPrompt(name string, args map[string]string) (map[string]any, error) {
	switch name {
	case "diagnose-failure":
		b := args["build"]
		if b == "" {
			return nil, fmt.Errorf("build argument is required")
		}
		return map[string]any{
			"description": "Diagnose failing Jenkins build " + b,
			"messages": []map[string]any{{
				"role": "user",
				"content": map[string]any{
					"type": "text",
					"text": fmt.Sprintf("Diagnose the failing Jenkins build %s. Call jenkins_failures (with smart=true) and jenkins_tests (with failed=true), identify the root cause, and suggest a concrete fix.", b),
				},
			}},
		}, nil
	case "triage-job":
		j := args["job"]
		if j == "" {
			return nil, fmt.Errorf("job argument is required")
		}
		return map[string]any{
			"description": "Triage recent builds of " + j,
			"messages": []map[string]any{{
				"role": "user",
				"content": map[string]any{
					"type": "text",
					"text": fmt.Sprintf("Inspect recent builds of Jenkins job %s using jenkins_builds (limit=10) and summarize pass rate, recent failures, and likely regressions.", j),
				},
			}},
		}, nil
	case "monitor-build":
		b := args["build"]
		if b == "" {
			return nil, fmt.Errorf("build argument is required")
		}
		return map[string]any{
			"description": "Monitor Jenkins build " + b,
			"messages": []map[string]any{{
				"role": "user",
				"content": map[string]any{
					"type": "text",
					"text": fmt.Sprintf("Monitor Jenkins build %s using MCP events (jenkins.build.stage_updated, jenkins.input.required, jenkins.build.completed) and report when it finishes or needs approval.", b),
				},
			}},
		}, nil
	default:
		return nil, fmt.Errorf("unknown prompt %q", name)
	}
}
