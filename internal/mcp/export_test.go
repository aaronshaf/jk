package mcp

type ContractTool struct {
	Name      string
	Required  []string
	Props     map[string]string
	Enums     map[string][]string
	BuildArgs func(map[string]any) ([]string, string, error)
}

func ContractTools() []ContractTool {
	var out []ContractTool
	for _, t := range registeredTools() {
		ct := ContractTool{Name: t.Name, Required: t.InputSchema.Required, Props: map[string]string{}, Enums: map[string][]string{}, BuildArgs: t.BuildArgs}
		for k, p := range t.InputSchema.Properties {
			ct.Props[k] = p.Type
			if len(p.Enum) > 0 {
				ct.Enums[k] = p.Enum
			}
		}
		out = append(out, ct)
	}
	return out
}
