package output

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func FuzzEscapeXML(f *testing.F) {
	f.Add("hello <world> & \"quotes\"")
	f.Add("\x1b[31mred\x1b[0m\x00\x07]]>")
	f.Add("invalid\xffutf8")
	f.Fuzz(func(t *testing.T, s string) {
		doc := GenericXML("root", "item", map[string]any{"text": s})
		dec := xml.NewDecoder(strings.NewReader(doc))
		for {
			_, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("GenericXML produced invalid XML for %q: %v\n%s", s, err, doc)
			}
		}
	})
}
