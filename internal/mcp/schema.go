package mcp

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
