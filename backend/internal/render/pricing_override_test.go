package render

import (
	"bytes"
	"io/fs"
	"os"
	"strings"
	"testing"
)

func TestPricingThemeOverride(t *testing.T) {
	override := os.DirFS("testdata/themes/pricing-override")
	e, err := New(Options{Layers: []fs.FS{override}})
	if err != nil {
		t.Fatal(err)
	}
	v := minimalView()
	v.Sections = []Section{{ID: "sec-po", Type: "pricing", Content: map[string]any{
		"tiers": []any{
			map[string]any{"name": "A", "prices": []any{map[string]any{"period": "year", "price": 10.0}}},
			map[string]any{"name": "B", "price": 3.0},
		},
		"periods": []any{map[string]any{"key": "month", "label": "Monthly"}, map[string]any{"key": "year", "label": "Yearly"}},
		"matrix":  map[string]any{"rows": []any{map[string]any{"feature": "F", "values": []any{"yes", "no"}}}},
	}}}
	var buf bytes.Buffer
	if err := e.RenderPage(&buf, v); err != nil {
		t.Fatal(err)
	}
	got := mainInner(t, buf.String())
	if !strings.Contains(got, `class="custom-pricing"`) || strings.Count(got, `class="custom-tier"`) != 2 || strings.Contains(got, "hm-pricing") {
		t.Fatalf("override not used:\n%s", got)
	}

	th, err := LoadTheme(Chain{override, DefaultFS()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(th.Sections["pricing"].Template, "custom-pricing") || th.Sections["pricing"].Schema == nil {
		t.Fatal("override template with the default schema expected")
	}
}
