package mcp

import "fmt"

func extra100Tools() []toolDef {
	ro := toolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: true}
	rw := toolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: true}
	dest := toolAnnotations{ReadOnlyHint: false, DestructiveHint: true, IdempotentHint: false, OpenWorldHint: true}

	return []toolDef{
		{
			Name:        "jenkins_wfapi_runs",
			Title:       "List Pipeline Runs (wfapi)",
			Description: "List recent pipeline runs via /wfapi/runs (works without Blue Ocean).",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"job": {Type: "string", Description: "Job URL or pipeline locator"},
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
				return []string{"runs", "--json", j}, "", nil
			},
		},
		{
			Name:        "jenkins_changes",
			Title:       "List Build SCM Changesets",
			Description: "List SCM commits, authors, and affected paths for a build.",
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
				return []string{"changes", "--json", b}, "", nil
			},
		},
		{
			Name:        "jenkins_fingerprint",
			Title:       "Inspect Artifact Fingerprint",
			Description: "Inspect a Jenkins artifact fingerprint by MD5 hash.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"md5": {Type: "string", Description: "Artifact MD5 hex hash"},
				}),
				Required: []string{"md5"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				h := strArg(a, "md5")
				if h == "" {
					return nil, "", fmt.Errorf("md5 is required")
				}
				return []string{"fingerprint", "--json", h}, "", nil
			},
		},
		{
			Name:        "jenkins_create_folder",
			Title:       "Create Jenkins Folder",
			Description: "Create a CloudBees Folder at root or inside an optional parent folder.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"name":   {Type: "string", Description: "Folder name"},
					"parent": {Type: "string", Description: "Optional parent folder locator"},
				}),
				Required: []string{"name"},
			},
			Annotations: rw,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				n := strArg(a, "name")
				if n == "" {
					return nil, "", fmt.Errorf("name is required")
				}
				args := []string{"folder", "--json"}
				if p := strArg(a, "parent"); p != "" {
					args = append(args, "--parent", p)
				}
				return append(args, n), "", nil
			},
		},
		{
			Name:        "jenkins_script",
			Title:       "Execute Jenkins Groovy Script",
			Description: "Execute a Groovy script on the Jenkins controller (/scriptText, admin only).",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"script": {Type: "string", Description: "Groovy script source"},
				}),
				Required: []string{"script"},
			},
			Annotations: dest,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				s := strArg(a, "script")
				if s == "" {
					return nil, "", fmt.Errorf("script is required")
				}
				return []string{"script", s}, "", nil
			},
		},
		{
			Name:        "jenkins_stage_detail",
			Title:       "Inspect Pipeline Stage Flow Nodes (wfapi)",
			Description: "Fetch child flow nodes for a stage via /execution/node/{id}/wfapi/describe.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build":   {Type: "string", Description: "Build URL or pipeline locator"},
					"node_id": {Type: "string", Description: "Stage ID from jenkins_stages"},
				}),
				Required: []string{"build", "node_id"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				b, n := strArg(a, "build"), strArg(a, "node_id")
				if b == "" || n == "" {
					return nil, "", fmt.Errorf("build and node_id are required")
				}
				return []string{"stages", "--node-detail", n, "--json", b}, "", nil
			},
		},
		{
			Name:        "jenkins_last_build_number",
			Title:       "Resolve Build Number Alias",
			Description: "Resolve lastBuild, lastSuccessfulBuild, lastFailedBuild, lastCompletedBuild, lastStableBuild, or lastUnstableBuild to its build number.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"job":   {Type: "string", Description: "Job URL or pipeline locator"},
					"alias": {Type: "string", Description: "Build alias (default lastBuild)", Enum: []string{"lastBuild", "lastSuccessfulBuild", "lastFailedBuild", "lastCompletedBuild", "lastStableBuild", "lastUnstableBuild"}},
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
				alias := strArg(a, "alias")
				if alias == "" {
					alias = "lastBuild"
				}
				return []string{"job", "--last-number", alias, "--json", j}, "", nil
			},
		},
		{
			Name:        "jenkins_agent_log",
			Title:       "Read Agent Connection Log",
			Description: "Fetch /computer/{name}/logText/progressiveText for a Jenkins agent node.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"name": {Type: "string", Description: "Agent name"},
				}),
				Required: []string{"name"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				n := strArg(a, "name")
				if n == "" {
					return nil, "", fmt.Errorf("name is required")
				}
				return []string{"agents", "--log", n}, "", nil
			},
		},
		{
			Name:        "jenkins_credential_domains",
			Title:       "List Credential Domains",
			Description: "List credential domains under the system credentials store (never exposes secrets).",
			InputSchema: jsonSchema{
				Type:       "object",
				Properties: withProfileProp(map[string]schemaProp{}),
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				return []string{"credentials", "--domains", "--json"}, "", nil
			},
		},
		{
			Name:        "jenkins_view_config",
			Title:       "Read View config.xml",
			Description: "Fetch raw config.xml for a Jenkins view.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"name": {Type: "string", Description: "View name"},
				}),
				Required: []string{"name"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				n := strArg(a, "name")
				if n == "" {
					return nil, "", fmt.Errorf("name is required")
				}
				return []string{"views", "--config", n}, "", nil
			},
		},
		{
			Name:        "jenkins_doctor",
			Title:       "Diagnose Jenkins Connectivity & Auth",
			Description: "Run non-destructive jk doctor checks for config, credentials, TLS, Jenkins version, and Blue Ocean availability.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build": {Type: "string", Description: "Optional build URL or locator to verify read access"},
				}),
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				args := []string{"doctor", "--json"}
				if b := strArg(a, "build"); b != "" {
					args = append(args, b)
				}
				return args, "", nil
			},
		},
		{
			Name:        "jenkins_profile_action",
			Title:       "Switch or Delete Named Profile",
			Description: "Set the default profile (use) or delete a named profile from ~/.config/jk/config.json.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: map[string]schemaProp{
					"action": {Type: "string", Description: "use or delete", Enum: []string{"use", "delete"}},
					"name":   {Type: "string", Description: "Profile name"},
				},
				Required: []string{"action", "name"},
			},
			Annotations: rw,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				act, n := strArg(a, "action"), strArg(a, "name")
				if n == "" {
					return nil, "", fmt.Errorf("name is required")
				}
				switch act {
				case "use":
					return []string{"profiles", "use", "--json", n}, "", nil
				case "delete":
					return []string{"profiles", "delete", "--json", n}, "", nil
				default:
					return nil, "", fmt.Errorf("action must be use or delete")
				}
			},
		},
	}
}
