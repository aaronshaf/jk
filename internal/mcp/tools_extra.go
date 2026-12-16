package mcp

import (
	"fmt"
	"sort"
	"strings"
)

func extraRegisteredTools() []toolDef {
	ro := toolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: true}
	rw := toolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: true}
	dest := toolAnnotations{ReadOnlyHint: false, DestructiveHint: true, IdempotentHint: false, OpenWorldHint: true}

	return []toolDef{
		{
			Name:        "jenkins_stage_log",
			Title:       "Read Pipeline Stage Log (wfapi)",
			Description: "Fetch a pipeline stage/node log via /wfapi/log (works without Blue Ocean).",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build":   {Type: "string", Description: "Build URL or pipeline locator"},
					"node_id": {Type: "string", Description: "Stage or node ID from jenkins_stages"},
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
				return []string{"stages", "--node-log", n, "--json", b}, "", nil
			},
		},
		{
			Name:        "jenkins_agent",
			Title:       "Inspect Single Agent",
			Description: "Fetch detailed status or config.xml for a single Jenkins controller/agent node.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"name":   {Type: "string", Description: "Agent name (e.g. 'Built-In Node' or agent name)"},
					"config": {Type: "boolean", Description: "Return raw config.xml"},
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
				if boolArg(a, "config") {
					return []string{"agents", "--config", n}, "", nil
				}
				return []string{"agents", "--detail", n, "--json"}, "", nil
			},
		},
		{
			Name:        "jenkins_label",
			Title:       "Inspect Agent Label",
			Description: "Inspect executor counts, member nodes, and tied jobs for a Jenkins label.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"label": {Type: "string", Description: "Label name (e.g. built-in, linux)"},
				}),
				Required: []string{"label"},
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				l := strArg(a, "label")
				if l == "" {
					return nil, "", fmt.Errorf("label is required")
				}
				return []string{"label", "--json", l}, "", nil
			},
		},
		{
			Name:        "jenkins_view",
			Title:       "Inspect Single View",
			Description: "Inspect a Jenkins view and its member jobs.",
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
				return []string{"views", "--json", n}, "", nil
			},
		},
		{
			Name:        "jenkins_users",
			Title:       "Inspect Jenkins Users",
			Description: "Inspect the current user (me=true), a specific user by ID, or list all known users.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"me":      {Type: "boolean", Description: "Return the authenticated user (/me/api/json)"},
					"user_id": {Type: "string", Description: "Specific user ID"},
				}),
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				if boolArg(a, "me") {
					return []string{"users", "--me", "--json"}, "", nil
				}
				if id := strArg(a, "user_id"); id != "" {
					return []string{"users", "--json", id}, "", nil
				}
				return []string{"users", "--json"}, "", nil
			},
		},
		{
			Name:        "jenkins_credentials",
			Title:       "List Credential Metadata",
			Description: "List system credential IDs, types, and descriptions (never exposes secrets).",
			InputSchema: jsonSchema{
				Type:       "object",
				Properties: withProfileProp(map[string]schemaProp{}),
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				return []string{"credentials", "--json"}, "", nil
			},
		},
		{
			Name:        "jenkins_load",
			Title:       "Inspect Controller Load",
			Description: "Fetch /overallLoad/api/json executor and queue load statistics.",
			InputSchema: jsonSchema{
				Type:       "object",
				Properties: withProfileProp(map[string]schemaProp{}),
			},
			Annotations: ro,
			ReadOnly:    true,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				return []string{"system", "--load", "--json"}, "", nil
			},
		},
		// Mutating CRUD / lifecycle tools
		{
			Name:        "jenkins_build_action",
			Title:       "Manage Build Lifecycle",
			Description: "Update build description, toggle keep-log, delete, term, or kill a build.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"build":       {Type: "string", Description: "Build URL or pipeline locator"},
					"action":      {Type: "string", Description: "description, keep-log, delete, term, or kill", Enum: []string{"description", "keep-log", "delete", "term", "kill"}},
					"description": {Type: "string", Description: "New description text (for action=description)"},
				}),
				Required: []string{"build", "action"},
			},
			Annotations: dest,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				b, act := strArg(a, "build"), strArg(a, "action")
				if b == "" {
					return nil, "", fmt.Errorf("build is required")
				}
				switch act {
				case "description":
					return []string{"build", "--description", strArg(a, "description"), "--json", b}, "", nil
				case "keep-log":
					return []string{"build", "--keep-log", "--json", b}, "", nil
				case "delete":
					return []string{"build", "--delete", "--json", b}, "", nil
				case "term":
					return []string{"build", "--term", "--json", b}, "", nil
				case "kill":
					return []string{"build", "--kill", "--json", b}, "", nil
				default:
					return nil, "", fmt.Errorf("unknown build action %q", act)
				}
			},
		},
		{
			Name:        "jenkins_job_action",
			Title:       "Manage Job Lifecycle",
			Description: "Create, copy, update config.xml, rename, set description, wipe workspace, scan, enable, disable, or delete a Jenkins job.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"action":      {Type: "string", Description: "create, copy, set-config, rename, description, wipe-workspace, scan, enable, disable, or delete", Enum: []string{"create", "copy", "set-config", "rename", "description", "wipe-workspace", "scan", "enable", "disable", "delete"}},
					"job":         {Type: "string", Description: "Target job locator"},
					"name":        {Type: "string", Description: "New job name (for create, copy, rename)"},
					"folder":      {Type: "string", Description: "Optional parent folder locator (for create, copy)"},
					"copy_from":   {Type: "string", Description: "Source job name (for copy)"},
					"xml_data":    {Type: "string", Description: "config.xml content (for create, set-config)"},
					"description": {Type: "string", Description: "Job description text (for action=description)"},
				}),
				Required: []string{"action"},
			},
			Annotations: dest,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				act := strArg(a, "action")
				switch act {
				case "create":
					args := []string{"job", "--create", strArg(a, "name"), "--xml-data", strArg(a, "xml_data"), "--json"}
					if f := strArg(a, "folder"); f != "" {
						args = append(args, "--folder", f)
					}
					return args, "", nil
				case "copy":
					args := []string{"job", "--create", strArg(a, "name"), "--copy-from", strArg(a, "copy_from"), "--json"}
					if f := strArg(a, "folder"); f != "" {
						args = append(args, "--folder", f)
					}
					return args, "", nil
				case "set-config":
					return []string{"job", "--xml-data", strArg(a, "xml_data"), "--json", strArg(a, "job")}, "", nil
				case "rename":
					return []string{"job", "--rename", strArg(a, "name"), "--json", strArg(a, "job")}, "", nil
				case "description":
					return []string{"job", "--description", strArg(a, "description"), "--json", strArg(a, "job")}, "", nil
				case "wipe-workspace":
					return []string{"job", "--wipe-workspace", "--json", strArg(a, "job")}, "", nil
				case "scan":
					return []string{"job", "--scan", "--json", strArg(a, "job")}, "", nil
				case "enable":
					return []string{"job", "--enable", "--json", strArg(a, "job")}, "", nil
				case "disable":
					return []string{"job", "--disable", "--json", strArg(a, "job")}, "", nil
				case "delete":
					return []string{"job", "--delete", "--json", strArg(a, "job")}, "", nil
				default:
					return nil, "", fmt.Errorf("unknown job action %q", act)
				}
			},
		},
		{
			Name:        "jenkins_agent_action",
			Title:       "Manage Jenkins Agent",
			Description: "Toggle offline status, update config.xml, launch/reconnect, or delete a Jenkins agent node.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"name":     {Type: "string", Description: "Agent name"},
					"action":   {Type: "string", Description: "toggle-offline, set-config, launch, or delete", Enum: []string{"toggle-offline", "set-config", "launch", "delete"}},
					"message":  {Type: "string", Description: "Offline reason message (for toggle-offline)"},
					"xml_data": {Type: "string", Description: "Agent config.xml payload (for set-config)"},
				}),
				Required: []string{"name", "action"},
			},
			Annotations: dest,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				n, act := strArg(a, "name"), strArg(a, "action")
				if n == "" {
					return nil, "", fmt.Errorf("name is required")
				}
				switch act {
				case "toggle-offline":
					args := []string{"agents", "--toggle-offline", n, "--json"}
					if m := strArg(a, "message"); m != "" {
						args = append(args, "--message", m)
					}
					return args, "", nil
				case "set-config":
					return []string{"agents", "--set-config", n, "--xml-data", strArg(a, "xml_data"), "--json"}, "", nil
				case "launch":
					return []string{"agents", "--launch", n, "--json"}, "", nil
				case "delete":
					return []string{"agents", "--delete", n, "--json"}, "", nil
				default:
					return nil, "", fmt.Errorf("unknown agent action %q", act)
				}
			},
		},
		{
			Name:        "jenkins_view_action",
			Title:       "Manage Jenkins Views",
			Description: "Create a view, update config.xml, add/remove a job in a view, or delete a view.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"action":   {Type: "string", Description: "create, set-config, add-job, remove-job, or delete", Enum: []string{"create", "set-config", "add-job", "remove-job", "delete"}},
					"view":     {Type: "string", Description: "View name"},
					"job":      {Type: "string", Description: "Job name (for add-job / remove-job)"},
					"xml_data": {Type: "string", Description: "View config.xml payload (for set-config)"},
				}),
				Required: []string{"action", "view"},
			},
			Annotations: rw,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				act, v := strArg(a, "action"), strArg(a, "view")
				if v == "" {
					return nil, "", fmt.Errorf("view is required")
				}
				switch act {
				case "create":
					return []string{"views", "--create", v, "--json"}, "", nil
				case "set-config":
					return []string{"views", "--set-config", v, "--xml-data", strArg(a, "xml_data"), "--json"}, "", nil
				case "delete":
					return []string{"views", "--delete", v, "--json"}, "", nil
				case "add-job":
					return []string{"views", "--add-job", strArg(a, "job"), "--json", v}, "", nil
				case "remove-job":
					return []string{"views", "--remove-job", strArg(a, "job"), "--json", v}, "", nil
				default:
					return nil, "", fmt.Errorf("unknown view action %q", act)
				}
			},
		},
		{
			Name:        "jenkins_system_action",
			Title:       "Manage Controller Quiet-Down / Restart / Reload",
			Description: "Put Jenkins into quiet-down mode, cancel quiet-down, schedule a safe restart, trigger immediate restart, or reload configuration from disk.",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"action": {Type: "string", Description: "quiet-down, cancel-quiet-down, safe-restart, restart, or reload", Enum: []string{"quiet-down", "cancel-quiet-down", "safe-restart", "restart", "reload"}},
					"reason": {Type: "string", Description: "Reason message (for quiet-down)"},
				}),
				Required: []string{"action"},
			},
			Annotations: dest,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				switch strArg(a, "action") {
				case "quiet-down":
					args := []string{"system", "--quiet-down", "--json"}
					if r := strArg(a, "reason"); r != "" {
						args = append(args, "--reason", r)
					}
					return args, "", nil
				case "cancel-quiet-down":
					return []string{"system", "--cancel-quiet-down", "--json"}, "", nil
				case "safe-restart":
					return []string{"system", "--safe-restart", "--json"}, "", nil
				case "restart":
					return []string{"system", "--restart", "--json"}, "", nil
				case "reload":
					return []string{"system", "--reload", "--json"}, "", nil
				default:
					return nil, "", fmt.Errorf("unknown system action")
				}
			},
		},
		{
			Name:        "jenkins_plugin_install",
			Title:       "Install Jenkins Plugin",
			Description: "Schedule installation of a Jenkins plugin by shortName[@version].",
			InputSchema: jsonSchema{
				Type: "object",
				Properties: withProfileProp(map[string]schemaProp{
					"plugin": {Type: "string", Description: "Plugin shortName or shortName@version"},
				}),
				Required: []string{"plugin"},
			},
			Annotations: dest,
			ReadOnly:    false,
			BuildArgs: func(a map[string]any) ([]string, string, error) {
				p := strArg(a, "plugin")
				if p == "" {
					return nil, "", fmt.Errorf("plugin is required")
				}
				return []string{"plugins", "--install", p, "--json"}, "", nil
			},
		},
	}
}

func appendSortedParams(args []string, pm map[string]any) []string {
	keys := make([]string, 0, len(pm))
	for k := range pm {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "-p", fmt.Sprintf("%s=%v", k, strings.TrimSpace(fmt.Sprint(pm[k]))))
	}
	return args
}
