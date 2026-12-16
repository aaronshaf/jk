package mcp

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type schemaProp struct {
	Type        string                `json:"type"`
	Description string                `json:"description,omitempty"`
	Enum        []string              `json:"enum,omitempty"`
	Items       *schemaProp           `json:"items,omitempty"`
	Properties  map[string]schemaProp `json:"properties,omitempty"`
}

type jsonSchema struct {
	Type       string                `json:"type"`
	Properties map[string]schemaProp `json:"properties,omitempty"`
	Required   []string              `json:"required,omitempty"`
}

type toolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

type toolDef struct {
	Name         string                                                                `json:"name"`
	Title        string                                                                `json:"title,omitempty"`
	Description  string                                                                `json:"description"`
	InputSchema  jsonSchema                                                            `json:"inputSchema"`
	OutputSchema *jsonSchema                                                           `json:"outputSchema,omitempty"`
	Annotations  toolAnnotations                                                       `json:"annotations"`
	ReadOnly     bool                                                                  `json:"-"`
	BuildArgs    func(args map[string]any) (cliArgs []string, stdin string, err error) `json:"-"`
}

func withProfileProp(props map[string]schemaProp) map[string]schemaProp {
	out := make(map[string]schemaProp, len(props)+1)
	for k, v := range props {
		out[k] = v
	}
	out["profile"] = schemaProp{Type: "string", Description: "Optional named profile from ~/.config/jk/config.json"}
	return out
}

func strArg(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func boolArg(m map[string]any, key string) bool {
	v, ok := m[key]
	if !ok || v == nil {
		return false
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func intArg(m map[string]any, key string) int {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case string:
		i, _ := strconv.Atoi(strings.TrimSpace(n))
		return i
	}
	return 0
}

func registeredTools() []toolDef {
	ro := toolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: true}
	rw := toolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: true}
	dest := toolAnnotations{ReadOnlyHint: false, DestructiveHint: true, IdempotentHint: false, OpenWorldHint: true}

	tools := []toolDef{
		{
			Name:        "jenkins_build",
			Title:       "Inspect Jenkins Build",
			Description: "Inspect build nodes (Blue Ocean) or classic build metadata (--info) for a build URL or locator.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build": {Type: "string", Description: "Build URL or pipeline locator (e.g. pipelines/MyJob/42)"},
					"info":  {Type: "boolean", Description: "Fetch classic /api/json metadata (causes, parameters, artifacts, keepLog) in 1 HTTP request"},
				}),
				Required: []string{"build"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				b := strArg(a, "build")
				if b == "" {
					return nil, "", fmt.Errorf("build is required")
				}
				args := []string{"build", "--json"}
				if boolArg(a, "info") {
					args = append(args, "--info")
				}
				return append(args, b), "", nil
			},
		},
		{
			Name:        "jenkins_builds",
			Title:       "List Recent Builds",
			Description: "List recent builds for a Jenkins job or pipeline.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"job":   {Type: "string", Description: "Job URL or pipeline locator"},
					"limit": {Type: "integer", Description: "Max builds to return (default 5, max 100)"},
				}),
				Required: []string{"job"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				j := strArg(a, "job")
				if j == "" {
					return nil, "", fmt.Errorf("job is required")
				}
				args := []string{"builds", "--json"}
				if lim := intArg(a, "limit"); lim > 0 {
					args = append(args, "--limit", strconv.Itoa(lim))
				}
				return append(args, j), "", nil
			},
		},
		{
			Name:        "jenkins_failures",
			Title:       "Inspect Build Failures",
			Description: "Recursively find failed nodes in a build and its sub-builds, with optional smart/tail/grep console filtering.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build":   {Type: "string", Description: "Build URL or pipeline locator"},
					"shallow": {Type: "boolean", Description: "Skip sub-build traversal"},
					"smart":   {Type: "boolean", Description: "Include last 100 lines plus error/fail/exception/fatal lines"},
					"tail":    {Type: "integer", Description: "Include last N lines of failed node console logs"},
					"grep":    {Type: "string", Description: "Regex filter for failed node console logs"},
					"full":    {Type: "boolean", Description: "Include full failed node console output"},
				}),
				Required: []string{"build"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				b := strArg(a, "build")
				if b == "" {
					return nil, "", fmt.Errorf("build is required")
				}
				args := []string{"failures", "--json"}
				if boolArg(a, "shallow") {
					args = append(args, "--shallow")
				}
				switch {
				case boolArg(a, "smart"):
					args = append(args, "--smart")
				case intArg(a, "tail") > 0:
					args = append(args, "--tail", strconv.Itoa(intArg(a, "tail")))
				case strArg(a, "grep") != "":
					args = append(args, "--grep", strArg(a, "grep"))
				case boolArg(a, "full"):
					args = append(args, "--full")
				}
				return append(args, b), "", nil
			},
		},
		{
			Name:        "jenkins_console",
			Title:       "Read Console Log",
			Description: "Fetch console output for a specific Blue Ocean node or full classic build console.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build":   {Type: "string", Description: "Build URL, pipeline locator, or Blue Ocean node URL"},
					"node_id": {Type: "string", Description: "Blue Ocean node ID (omit for node URL or when classic=true)"},
					"classic": {Type: "boolean", Description: "Fetch full classic /consoleText for the build"},
				}),
				Required: []string{"build"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				b := strArg(a, "build")
				if b == "" {
					return nil, "", fmt.Errorf("build is required")
				}
				args := []string{"console"}
				if boolArg(a, "classic") {
					args = append(args, "--classic", b)
					return args, "", nil
				}
				args = append(args, b)
				if n := strArg(a, "node_id"); n != "" {
					args = append(args, n)
				}
				return args, "", nil
			},
		},
		{
			Name:        "jenkins_tests",
			Title:       "Inspect JUnit Test Report",
			Description: "Fetch JUnit/xUnit test results and failure stacktraces for a build.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build":  {Type: "string", Description: "Build URL or pipeline locator"},
					"failed": {Type: "boolean", Description: "Return only failed test cases"},
				}),
				Required: []string{"build"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				b := strArg(a, "build")
				if b == "" {
					return nil, "", fmt.Errorf("build is required")
				}
				args := []string{"tests", "--json"}
				if boolArg(a, "failed") {
					args = append(args, "--failed")
				}
				return append(args, b), "", nil
			},
		},
		{
			Name:        "jenkins_artifacts",
			Title:       "List or Download Build Artifacts",
			Description: "List archived artifacts for a build, or download a single artifact by relative_path.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build":         {Type: "string", Description: "Build URL or pipeline locator"},
					"relative_path": {Type: "string", Description: "Optional artifact relativePath to download as text"},
				}),
				Required: []string{"build"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				b := strArg(a, "build")
				if b == "" {
					return nil, "", fmt.Errorf("build is required")
				}
				if rp := strArg(a, "relative_path"); rp != "" {
					return []string{"artifacts", "--download", rp, b}, "", nil
				}
				return []string{"artifacts", "--json", b}, "", nil
			},
		},
		{
			Name:        "jenkins_stages",
			Title:       "Inspect Pipeline Stages (wfapi)",
			Description: "Fetch pipeline stages via /wfapi/describe (works without Blue Ocean).",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build": {Type: "string", Description: "Build URL or pipeline locator"},
				}),
				Required: []string{"build"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				b := strArg(a, "build")
				if b == "" {
					return nil, "", fmt.Errorf("build is required")
				}
				return []string{"stages", "--json", b}, "", nil
			},
		},
		{
			Name:        "jenkins_jobs",
			Title:       "List Jobs & Folders",
			Description: "List jobs and folders at root or inside a specific folder.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"folder": {Type: "string", Description: "Optional folder URL or path"},
				}),
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				args := []string{"jobs", "--json"}
				if f := strArg(a, "folder"); f != "" {
					args = append(args, f)
				}
				return args, "", nil
			},
		},
		{
			Name:        "jenkins_job",
			Title:       "Inspect Job Details",
			Description: "Fetch job metadata, parameter definitions, or config.xml.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"job":    {Type: "string", Description: "Job URL or path"},
					"config": {Type: "boolean", Description: "Return raw config.xml"},
				}),
				Required: []string{"job"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				j := strArg(a, "job")
				if j == "" {
					return nil, "", fmt.Errorf("job is required")
				}
				if boolArg(a, "config") {
					return []string{"job", "--config", j}, "", nil
				}
				return []string{"job", "--json", j}, "", nil
			},
		},
		{
			Name:        "jenkins_queue",
			Title:       "Inspect Build Queue",
			Description: "List items currently waiting in the Jenkins build queue.",
			InputSchema: jsonSchema{
				Type:       "object",
				Properties: withProfileProp(map[string]schemaProp{}),
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				return []string{"queue", "--json"}, "", nil
			},
		},
		{
			Name:        "jenkins_agents",
			Title:       "List Jenkins Agents",
			Description: "List Jenkins controller and agent nodes with executor and online/offline status.",
			InputSchema: jsonSchema{
				Type:       "object",
				Properties: withProfileProp(map[string]schemaProp{}),
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				return []string{"agents", "--json"}, "", nil
			},
		},
		{
			Name:        "jenkins_views",
			Title:       "List Jenkins Views",
			Description: "List top-level Jenkins views.",
			InputSchema: jsonSchema{
				Type:       "object",
				Properties: withProfileProp(map[string]schemaProp{}),
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				return []string{"views", "--json"}, "", nil
			},
		},
		{
			Name:        "jenkins_plugins",
			Title:       "List Installed Plugins",
			Description: "List installed Jenkins plugins and update availability.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"updates": {Type: "boolean", Description: "Only include plugins with updates available"},
				}),
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				args := []string{"plugins", "--json"}
				if boolArg(a, "updates") {
					args = append(args, "--updates")
				}
				return args, "", nil
			},
		},
		{
			Name:        "jenkins_server",
			Title:       "Inspect Jenkins Server Info",
			Description: "Fetch Jenkins controller version, mode, executor count, and quiet-down status.",
			InputSchema: jsonSchema{
				Type:       "object",
				Properties: withProfileProp(map[string]schemaProp{}),
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				return []string{"server", "--json"}, "", nil
			},
		},
		{
			Name:        "jenkins_inputs",
			Title:       "List Pending Pipeline Inputs",
			Description: "List paused manual approval input steps on a build.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build": {Type: "string", Description: "Build URL or pipeline locator"},
				}),
				Required: []string{"build"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				b := strArg(a, "build")
				if b == "" {
					return nil, "", fmt.Errorf("build is required")
				}
				return []string{"input", "--json", b}, "", nil
			},
		},
		{
			Name:        "jenkins_profiles",
			Title:       "List Configured Profiles",
			Description: "List named Jenkins server profiles in ~/.config/jk/config.json.",
			InputSchema: jsonSchema{
				Type:       "object",
				Properties: map[string]schemaProp{},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				return []string{"profiles", "--json"}, "", nil
			},
		},
		// Mutating tools
		{
			Name:        "jenkins_trigger",
			Title:       "Trigger Jenkins Build",
			Description: "Trigger a new build for a job, optionally with parameters and --wait.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"job":           {Type: "string", Description: "Job URL or pipeline locator"},
					"params":        {Type: "object", Description: "Key-value build parameters"},
					"wait":          {Type: "boolean", Description: "Wait until build number is assigned"},
					"wait_complete": {Type: "boolean", Description: "Wait until build completes"},
				}),
				Required: []string{"job"},
			},
			Annotations: rw,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				j := strArg(a, "job")
				if j == "" {
					return nil, "", fmt.Errorf("job is required")
				}
				args := []string{"trigger", "--json"}
				if pm, ok := a["params"].(map[string]any); ok {
					keys := make([]string, 0, len(pm))
					for k := range pm {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					for _, k := range keys {
						args = append(args, "-p", fmt.Sprintf("%s=%v", k, pm[k]))
					}
				}
				if boolArg(a, "wait_complete") {
					args = append(args, "--wait-complete")
				} else if boolArg(a, "wait") {
					args = append(args, "--wait")
				}
				return append(args, j), "", nil
			},
		},
		{
			Name:        "jenkins_stop",
			Title:       "Stop Running Build",
			Description: "Abort a currently running Jenkins build.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build": {Type: "string", Description: "Build URL or pipeline locator"},
				}),
				Required: []string{"build"},
			},
			Annotations: dest,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				b := strArg(a, "build")
				if b == "" {
					return nil, "", fmt.Errorf("build is required")
				}
				return []string{"stop", "--json", b}, "", nil
			},
		},
		{
			Name:        "jenkins_retrigger",
			Title:       "Retrigger or Restart Build",
			Description: "Replay a build or restart a Declarative Pipeline from a named stage.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build": {Type: "string", Description: "Build URL or pipeline locator"},
					"stage": {Type: "string", Description: "Optional stage name to restart from"},
				}),
				Required: []string{"build"},
			},
			Annotations: rw,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				b := strArg(a, "build")
				if b == "" {
					return nil, "", fmt.Errorf("build is required")
				}
				args := []string{"retrigger", "--json"}
				if st := strArg(a, "stage"); st != "" {
					args = append(args, "--stage", st)
				}
				return append(args, b), "", nil
			},
		},
		{
			Name:        "jenkins_input_action",
			Title:       "Approve or Abort Pipeline Input",
			Description: "Approve (proceed, optionally with params) or abort a paused pipeline input step.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build":    {Type: "string", Description: "Build URL or pipeline locator"},
					"input_id": {Type: "string", Description: "Input step ID"},
					"action":   {Type: "string", Description: "proceed or abort", Enum: []string{"proceed", "abort"}},
					"params":   {Type: "object", Description: "Optional key-value input parameters (for action=proceed)"},
				}),
				Required: []string{"build", "input_id", "action"},
			},
			Annotations: dest,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				b := strArg(a, "build")
				id := strArg(a, "input_id")
				act := strArg(a, "action")
				if b == "" || id == "" {
					return nil, "", fmt.Errorf("build and input_id are required")
				}
				switch act {
				case "proceed":
					args := []string{"input", "--json", "--proceed", id}
					if pm, ok := a["params"].(map[string]any); ok {
						args = appendSortedParams(args, pm)
					}
					return append(args, b), "", nil
				case "abort":
					return []string{"input", "--json", "--abort", id, b}, "", nil
				default:
					return nil, "", fmt.Errorf("action must be proceed or abort")
				}
			},
		},
		{
			Name:        "jenkins_queue_cancel",
			Title:       "Cancel Queued Build",
			Description: "Cancel an item in the Jenkins build queue by ID.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"id": {Type: "integer", Description: "Queue item ID"},
				}),
				Required: []string{"id"},
			},
			Annotations: dest,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				id := intArg(a, "id")
				if id <= 0 {
					return nil, "", fmt.Errorf("positive integer id is required")
				}
				return []string{"queue", "cancel", "--json", strconv.Itoa(id)}, "", nil
			},
		},
		{
			Name:        "jenkins_api",
			Title:       "Raw Jenkins REST API Request",
			Description: "Send an arbitrary authenticated HTTP request to any Jenkins REST API path.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"method":       {Type: "string", Description: "HTTP method (GET, POST, PUT, DELETE)"},
					"path":         {Type: "string", Description: "Jenkins API path (e.g. /api/json)"},
					"tree":         {Type: "string", Description: "Optional Jenkins ?tree= projection"},
					"depth":        {Type: "integer", Description: "Optional Jenkins ?depth= parameter"},
					"data":         {Type: "string", Description: "Optional request body"},
					"content_type": {Type: "string", Description: "Optional Content-Type header"},
				}),
				Required: []string{"method", "path"},
			},
			Annotations: dest,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				m := strings.ToUpper(strArg(a, "method"))
				p := strArg(a, "path")
				if m == "" || p == "" {
					return nil, "", fmt.Errorf("method and path are required")
				}
				args := []string{"api", m, p}
				if t := strArg(a, "tree"); t != "" {
					args = append(args, "--tree", t)
				}
				if d := intArg(a, "depth"); d > 0 {
					args = append(args, "--depth", strconv.Itoa(d))
				}
				if body := strArg(a, "data"); body != "" {
					args = append(args, "--data", body)
				}
				if ct := strArg(a, "content_type"); ct != "" {
					args = append(args, "--content-type", ct)
				}
				return args, "", nil
			},
		},
	}
	tools = append(tools, extraRegisteredTools()...)
	tools = append(tools, extra100Tools()...)
	defaultOut := &jsonSchema{Type: "object"}
	for i := range tools {
		if tools[i].OutputSchema == nil {
			tools[i].OutputSchema = defaultOut
		}
	}
	return tools
}
