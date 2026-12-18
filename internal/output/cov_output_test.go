package output

import (
	"strings"
	"testing"
)

func TestCovGenericXML(t *testing.T) {
	t.Run("nil", func(t *testing.T) {
		got := GenericXML("root", "item", nil)
		if !strings.Contains(got, "<root/>") {
			t.Fatalf("unexpected nil XML: %s", got)
		}
	})

	t.Run("empty map and empty slice", func(t *testing.T) {
		gotMap := GenericXML("root", "item", map[string]any{})
		if !strings.Contains(gotMap, "<root/>") {
			t.Fatalf("unexpected empty map XML: %s", gotMap)
		}
		gotSlice := GenericXML("items", "item", []any{})
		if !strings.Contains(gotSlice, `<items count="0"/>`) {
			t.Fatalf("unexpected empty slice XML: %s", gotSlice)
		}
	})

	t.Run("nested maps slices booleans numbers weird tags and invalid utf8/ansi", func(t *testing.T) {
		input := map[string]any{
			"1digit":  true,
			"!symbol": 42.5,
			"":        "empty-key",
			"bad\x00": "val\x1b[31mred\x1b[0m\xff",
			"nested": map[string]any{
				"items": []any{"a", false, 7},
			},
		}
		got := GenericXML("root", "", input)
		for _, want := range []string{
			"<_digit>true</_digit>",
			"<_symbol>42.5</_symbol>",
			"<item>empty-key</item>",
			"<bad>val",
			`<items count="3">`,
			"<item>a</item>",
			"<item>false</item>",
			"<item>7</item>",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("expected %q in:\n%s", want, got)
			}
		}
	})
}

func TestCovActionXML(t *testing.T) {
	okOut := ActionXML(ActionResult{Status: "ok", Action: "stop"})
	if !strings.Contains(okOut, `<result status="ok" action="stop"/>`) {
		t.Fatalf("unexpected ok ActionXML: %s", okOut)
	}

	errOut := ActionXML(ActionResult{
		Status:  "error",
		Action:  "retrigger",
		Message: "boom",
		URL:     "https://ci.example.com/job/1",
		Cause:   "network timeout",
	})
	for _, want := range []string{
		`<result status="error" action="retrigger">`,
		"<message>boom</message>",
		"<url>https://ci.example.com/job/1</url>",
		"<cause>network timeout</cause>",
		"</result>",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("expected %q in:\n%s", want, errOut)
		}
	}
}

func TestCovJSONLineSeparators(t *testing.T) {
	in := map[string]string{
		"text": "line1\u2028line2\u2029line3\\n",
	}
	got := JSON(in)
	if !strings.Contains(got, "line1\u2028line2\u2029line3") {
		t.Fatalf("expected raw U+2028/U+2029 in JSON output, got:\n%s", got)
	}
	if strings.Contains(got, `\u2028`) || strings.Contains(got, `\u2029`) {
		t.Fatalf("expected escaped \\u2028/\\u2029 to be unescaped, got:\n%s", got)
	}

	if gotErr := JSON(make(chan int)); gotErr != "null" {
		t.Fatalf("JSON(chan) = %q, want null", gotErr)
	}
	if gotXML := GenericXML("root", "item", make(chan int)); !strings.Contains(gotXML, "<root/>") {
		t.Fatalf("GenericXML(chan) = %q, want <root/>", gotXML)
	}
}
