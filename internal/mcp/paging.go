package mcp

import (
	"regexp"
	"strconv"
)

// listTools maps list tools to what they list. Each gets limit and offset
// inputs that map to the CLI's --limit and --offset flags.
var listTools = map[string]string{ //nolint:gosec // tool names, not credentials
	"jenkins_jobs":               "jobs",
	"jenkins_queue":              "queue items",
	"jenkins_agents":             "agents",
	"jenkins_views":              "views",
	"jenkins_view":               "jobs in the view",
	"jenkins_plugins":            "plugins",
	"jenkins_users":              "users",
	"jenkins_credentials":        "credentials",
	"jenkins_credential_domains": "credential domains",
	"jenkins_inputs":             "pending inputs",
	"jenkins_wfapi_runs":         "runs",
	"jenkins_changes":            "changes",
	"jenkins_tests":              "test cases",
	"jenkins_artifacts":          "artifacts",
}

// addPaging adds paging inputs to every list tool and appends the matching
// CLI flags. jenkins_builds already has limit, so it only gains offset and all.
func addPaging(tools []toolDef) []toolDef {
	for i := range tools {
		t := &tools[i]
		inner := t.BuildArgs
		switch what, paged := listTools[t.Name]; {
		case paged:
			t.InputSchema.Properties = withProps(t.InputSchema.Properties, map[string]schemaProp{
				"limit":  {Type: "integer", Description: "Return at most this many " + what + " (default: all). When more exist the result carries _meta nextOffset."},
				"offset": {Type: "integer", Description: "Skip this many " + what + " before listing; pass the previous _meta nextOffset to get the next page."},
			})
			t.BuildArgs = func(a map[string]any) ([]string, string, error) {
				args, stdin, err := inner(a)
				if err != nil {
					return nil, "", err
				}
				return withPageFlags(args, a), stdin, nil
			}
		case t.Name == "jenkins_builds":
			t.InputSchema.Properties = withProps(t.InputSchema.Properties, map[string]schemaProp{
				"offset": {Type: "integer", Description: "Skip this many of the newest builds; pass the previous _meta nextOffset to get older ones."},
				"all":    {Type: "boolean", Description: "Fetch every build, ignoring limit"},
			})
			t.BuildArgs = func(a map[string]any) ([]string, string, error) {
				args, stdin, err := inner(a)
				if err != nil {
					return nil, "", err
				}
				if off := intArg(a, "offset"); off != 0 {
					args = append(args, "--offset", strconv.Itoa(off))
				}
				if boolArg(a, "all") {
					args = append(args, "--all")
				}
				return args, stdin, nil
			}
		}
	}
	return tools
}

func withProps(base, extra map[string]schemaProp) map[string]schemaProp {
	out := make(map[string]schemaProp, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// withPageFlags appends --limit and --offset when set.
func withPageFlags(args []string, a map[string]any) []string {
	var flags []string
	if lim := intArg(a, "limit"); lim != 0 {
		flags = append(flags, "--limit", strconv.Itoa(lim))
	}
	if off := intArg(a, "offset"); off != 0 {
		flags = append(flags, "--offset", strconv.Itoa(off))
	}
	return append(args, flags...)
}

var moreResults = regexp.MustCompile(`(?m)^More results:.*--offset (\d+)`)

// pageMeta turns the CLI's "More results" stderr hint into result metadata.
func pageMeta(stderr string) map[string]any {
	m := moreResults.FindStringSubmatch(stderr)
	if m == nil {
		return nil
	}
	next, _ := strconv.Atoi(m[1])
	return map[string]any{"hasMore": true, "nextOffset": next}
}
