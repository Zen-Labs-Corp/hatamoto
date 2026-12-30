package render

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
)

// factNode is a Fact block of the shared test entry.
func factNode(field, format string) *builder.Node {
	return &builder.Node{ID: "f1", T: "fact", P: map[string]any{"entry": factEntryA, "field": field, "label": "Seats", "format": format}}
}

func TestFactWidgetRendersValueAndFormats(t *testing.T) {
	d := &factData{attrs: map[string]map[string]any{factEntryA: {"seats": 1234.5, "opens": "2027-01-05", "note": "<b>x</b>"}}}
	e, err := New(Options{Data: d})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ field, format, want string }{
		{"seats", "number", `<span class="hm-fact__l">Seats: </span><span class="hm-fact__v">1,234.5</span>`},
		{"opens", "date", `<span class="hm-fact__v">5 January 2027</span>`},
		{"note", "text", `<span class="hm-fact__v">&lt;b&gt;x&lt;/b&gt;</span>`},
	}
	for _, c := range cases {
		v := minimalView()
		v.Locale = "en"
		v.Doc = &builder.Doc{V: 2, Nodes: []*builder.Node{factNode(c.field, c.format)}}
		var b strings.Builder
		if err := e.RenderPage(&b, v); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(b.String(), c.want) {
			t.Errorf("%s/%s: want %s in\n%s", c.field, c.format, c.want, mainInner(t, b.String()))
		}
	}
}

func TestFactWidgetMissingIsEmptyPublicAndPlaceholderOnCanvas(t *testing.T) {
	e, err := New(Options{Data: &factData{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, canvas := range []bool{false, true} {
		v := minimalView()
		v.Doc, v.Canvas = &builder.Doc{V: 2, Nodes: []*builder.Node{factNode("seats", "text")}}, canvas
		var b strings.Builder
		if err := e.RenderPage(&b, v); err != nil {
			t.Fatal(err)
		}
		got := strings.Contains(b.String(), factCanvasPlaceholder)
		if got != canvas {
			t.Errorf("canvas=%v: placeholder present = %v", canvas, got)
		}
	}
}
