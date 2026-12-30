package entity

import (
	"strings"
	"testing"

	"encoding/json/jsontext"
)

// TestSanitizeRichTextKeepsFactSpan checks the stored form survives and is idempotent.
func TestSanitizeRichTextKeepsFactSpan(t *testing.T) {
	in := `<p>Open <span class="hm-fact" data-fact-entry="` + factTestID + `" data-fact-field="hours.friday"></span>.</p>`
	out := SanitizeRichText(in)
	if out != in {
		t.Fatalf("stored form changed:\n got %s\nwant %s", out, in)
	}
	if again := SanitizeRichText(out); again != out {
		t.Fatalf("not idempotent: %s", again)
	}
}

// TestSanitizeRichTextDropsBadFactAttrs checks invalid values and wrong elements are dropped.
func TestSanitizeRichTextDropsBadFactAttrs(t *testing.T) {
	cases := map[string]string{
		"bad uuid":   `<span class="hm-fact" data-fact-entry="x" data-fact-field="a"></span>`,
		"bad path":   `<span class="hm-fact" data-fact-entry="` + factTestID + `" data-fact-field="a..b"></span>`,
		"long path":  `<span data-fact-entry="` + factTestID + `" data-fact-field="a.b.c.d.e"></span>`,
		"on anchor":  `<a href="/x" data-fact-entry="` + factTestID + `" data-fact-field="a">t</a>`,
		"on div":     `<div data-fact-entry="` + factTestID + `" data-fact-field="a">t</div>`,
		"on span ev": `<span class="hm-fact" onclick="x()" data-fact-entry="` + factTestID + `" data-fact-field="a"></span>`,
	}
	for name, in := range cases {
		out := SanitizeRichText(in)
		if name == "on span ev" {
			if strings.Contains(out, "onclick") || !strings.Contains(out, FactEntryAttr) {
				t.Errorf("%s: %s", name, out)
			}
			continue
		}
		// A lone valid attribute may stay (renderers need both); a usable pair must not.
		if len(FactSpans(out)) != 0 {
			t.Errorf("%s: attribute kept: %s", name, out)
		}
	}
}

// TestSanitizeAttributesKeepsFactSpan checks the write path keeps the span under content.
func TestSanitizeAttributesKeepsFactSpan(t *testing.T) {
	span := `<span class="hm-fact" data-fact-entry="` + factTestID + `" data-fact-field="a"></span>`
	raw := jsontext.Value(`{"content":"<p>` + strings.ReplaceAll(span, `"`, `\"`) + `</p>"}`)
	out, err := SanitizeAttributesAgainst(raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), FactEntryAttr) {
		t.Fatalf("span dropped: %s", out)
	}
}
