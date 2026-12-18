package mcp_test

import (
	"testing"

	"github.com/aaronshaf/jk/internal/cli"
	"github.com/aaronshaf/jk/internal/mcp"
)

func sample(typ string, enum []string) any {
	if len(enum) > 0 {
		return enum[0]
	}
	switch typ {
	case "integer", "number":
		return 1
	case "boolean":
		return true
	case "array":
		return []any{"k=v"}
	case "object":
		return map[string]any{"k": "v"}
	}
	return "x"
}

// Every MCP tool, for every enum value of every enum property, must build a
// command line that resolves to a real jk subcommand.
func TestToolsMapToRealCLICommands(t *testing.T) {
	for _, tool := range mcp.ContractTools() {
		variants := []map[string]any{{}}
		for name, enum := range tool.Enums {
			var next []map[string]any
			for _, v := range enum {
				for _, base := range variants {
					m := map[string]any{}
					for k, x := range base {
						m[k] = x
					}
					m[name] = v
					next = append(next, m)
				}
			}
			variants = next
		}
		for _, args := range variants {
			for _, k := range []string{"limit", "offset"} {
				if _, ok := tool.Props[k]; ok {
					args[k] = 2
				}
			}
			for _, r := range tool.Required {
				if _, ok := args[r]; !ok {
					args[r] = sample(tool.Props[r], tool.Enums[r])
				}
			}
			cliArgs, _, err := tool.BuildArgs(args)
			if err != nil {
				for k, typ := range tool.Props {
					if _, ok := args[k]; !ok && k != "profile" {
						args[k] = sample(typ, tool.Enums[k])
					}
				}
				cliArgs, _, err = tool.BuildArgs(args)
			}
			if err != nil {
				t.Errorf("%s %v: BuildArgs failed: %v", tool.Name, args, err)
				continue
			}
			if err := cli.ResolveCommand(cliArgs); err != nil {
				t.Errorf("%s %v -> %v: %v", tool.Name, args, cliArgs, err)
			}
		}
	}
}
