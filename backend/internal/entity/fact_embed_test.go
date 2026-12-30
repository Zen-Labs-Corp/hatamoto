package entity

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const factTestID = "0b6f7f3e-8a5c-4c52-9d0e-1a2b3c4d5e6f"

// factSpan builds a stored fact span.
func factSpan(entry, field string) string {
	return fmt.Sprintf(`<span class="hm-fact" data-fact-entry="%s" data-fact-field="%s"></span>`, entry, field)
}

// TestFactSpans checks which spans are listed.
func TestFactSpans(t *testing.T) {
	other := "11111111-2222-3333-4444-555555555555"
	cases := []struct {
		name string
		in   string
		want []FactRef
	}{
		{"valid", "<p>Open " + factSpan(factTestID, "hours.friday") + "</p>", []FactRef{{factTestID, "hours.friday"}}},
		{"upper uuid lowered", factSpan(strings.ToUpper(factTestID), "a"), []FactRef{{factTestID, "a"}}},
		{"bad uuid", factSpan("nope", "a"), nil},
		{"five segments", factSpan(factTestID, "a.b.c.d.e"), nil},
		{"empty segment", factSpan(factTestID, "a..b"), nil},
		{"angle bracket", factSpan(factTestID, "a<b"), nil},
		{"missing field", `<span data-fact-entry="` + factTestID + `"></span>`, nil},
		{"reversed attrs", `<span data-fact-field="x" data-fact-entry="` + factTestID + `"></span>`, []FactRef{{factTestID, "x"}}},
		{"nested", "<span>" + factSpan(factTestID, "a") + "</span><em>" + factSpan(other, "b") + "</em>",
			[]FactRef{{factTestID, "a"}, {other, "b"}}},
		{"no marker", "<p>plain</p>", nil},
	}
	for _, c := range cases {
		if got := FactSpans(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
	many := strings.Repeat(factSpan(factTestID, "a"), 50)
	if n := len(FactSpans(many)); n != 50 {
		t.Errorf("many: got %d spans", n)
	}
}

// TestFactEmbeds checks the attribute walker dedupes and sorts.
func TestFactEmbeds(t *testing.T) {
	other := "11111111-2222-3333-4444-555555555555"
	h := factSpan(factTestID, "hours.friday")
	attrs := map[string]any{
		"content": h,
		"page_doc": map[string]any{"v": 2.0, "nodes": []any{
			map[string]any{"t": "fact", "p": map[string]any{"entry": other, "field": "phone"}},
			map[string]any{"t": "fact", "p": map[string]any{"entry": "bad", "field": "phone"}},
			map[string]any{"t": "richtext", "p": map[string]any{"html": h + factSpan(factTestID, "a")}},
		}},
		"x": []any{h, "text"},
	}
	want := []FactRef{{factTestID, "a"}, {factTestID, "hours.friday"}, {other, "phone"}}
	if got := FactEmbeds(attrs); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if got := FactEmbeds(nil); len(got) != 0 {
		t.Fatalf("nil attrs: %v", got)
	}
}
