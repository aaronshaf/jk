package output

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

var jsonUnmarshal = json.Unmarshal

// GenericXML renders any JSON-serializable Go value as well-formed, sanitized
// XML 1.0 under <rootTag>, using itemTag for slice elements.
func GenericXML(rootTag, itemTag string, v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return xmlHeader + "\n<" + rootTag + "/>"
	}
	var decoded any
	if err := jsonUnmarshal(b, &decoded); err != nil {
		return xmlHeader + "\n<" + rootTag + "/>"
	}
	var lines []string
	lines = append(lines, xmlHeader)
	renderXMLValue(&lines, rootTag, itemTag, decoded, 0)
	return strings.Join(lines, "\n")
}

func renderXMLValue(lines *[]string, tag, itemTag string, v any, depth int) {
	indent := strings.Repeat("  ", depth)
	tag = sanitizeXMLTag(tag)
	switch val := v.(type) {
	case nil:
		*lines = append(*lines, fmt.Sprintf("%s<%s/>", indent, tag))
	case map[string]any:
		if len(val) == 0 {
			*lines = append(*lines, fmt.Sprintf("%s<%s/>", indent, tag))
			return
		}
		*lines = append(*lines, fmt.Sprintf("%s<%s>", indent, tag))
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			renderXMLValue(lines, k, "item", val[k], depth+1)
		}
		*lines = append(*lines, fmt.Sprintf("%s</%s>", indent, tag))
	case []any:
		if len(val) == 0 {
			*lines = append(*lines, fmt.Sprintf("%s<%s count=\"0\"/>", indent, tag))
			return
		}
		*lines = append(*lines, fmt.Sprintf("%s<%s count=\"%d\">", indent, tag, len(val)))
		childTag := itemTag
		if childTag == "" {
			childTag = "item"
		}
		for _, elem := range val {
			renderXMLValue(lines, childTag, "item", elem, depth+1)
		}
		*lines = append(*lines, fmt.Sprintf("%s</%s>", indent, tag))
	case string:
		*lines = append(*lines, fmt.Sprintf("%s<%s>%s</%s>", indent, tag, EscapeXML(val), tag))
	case float64:
		*lines = append(*lines, fmt.Sprintf("%s<%s>%s</%s>", indent, tag, num(val), tag))
	case bool:
		*lines = append(*lines, fmt.Sprintf("%s<%s>%t</%s>", indent, tag, val, tag))
	default:
		*lines = append(*lines, fmt.Sprintf("%s<%s>%s</%s>", indent, tag, EscapeXML(fmt.Sprint(val)), tag))
	}
}

func sanitizeXMLTag(s string) string {
	var b strings.Builder
	for i, r := range s {
		valid := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || (i > 0 && ((r >= '0' && r <= '9') || r == '-' || r == '.'))
		if valid {
			b.WriteRune(r)
		} else if i == 0 {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "item"
	}
	return b.String()
}
