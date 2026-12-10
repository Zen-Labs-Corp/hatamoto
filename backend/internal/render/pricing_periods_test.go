package render

import (
	"bytes"
	"strings"
	"testing"
)

func TestPricingPeriodsEdgeContent(t *testing.T) {
	t.Parallel()
	tiers := []any{
		map[string]any{"name": "A", "price": 1.0, "prices": []any{map[string]any{"period": "x", "price": 2.0}}},
		map[string]any{"name": "B", "price": nil},
	}
	period := func(k string) map[string]any { return map[string]any{"key": k, "label": k} }
	cases := map[string]map[string]any{
		"one period":    {"tiers": tiers, "periods": []any{period("a")}},
		"four periods":  {"tiers": tiers, "periods": []any{period("a"), period("b"), period("c"), period("d")}},
		"string":        {"tiers": tiers, "periods": "month"},
		"number":        {"tiers": tiers, "periods": 3.0},
		"values string": {"tiers": tiers, "matrix": map[string]any{"rows": []any{map[string]any{"feature": "f", "values": "yes"}}}},
		"prices number": {"tiers": []any{map[string]any{"name": "A", "price": 1.0, "prices": 5.0}}, "periods": []any{period("a"), period("b")}},
		"no tiers":      {"matrix": map[string]any{"rows": []any{map[string]any{"feature": "f", "group": "g", "values": []any{"yes"}}}}},
		"tiers string":  {"tiers": "none", "matrix": map[string]any{"rows": []any{map[string]any{"feature": "f"}}}},
		"rows string":   {"tiers": tiers, "matrix": map[string]any{"rows": "x"}},
		"three periods": {"tiers": tiers, "periods": []any{period("a"), period("b"), period("c")}},
		"orphan period": {"tiers": tiers, "periods": []any{period("a"), period("b")}},
	}
	e := newTestEngine(t, Options{})
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			v := minimalView()
			v.Sections = []Section{{ID: "sec-pp", Type: "pricing", Content: content}}
			var buf bytes.Buffer
			if err := e.RenderPage(&buf, v); err != nil {
				t.Fatal(err)
			}
			out := mainInner(t, buf.String())
			if p, ok := content["periods"].([]any); (!ok || len(p) < 2 || len(p) > 3) && strings.Contains(out, "hm-pricing__periods") {
				t.Errorf("period switch rendered for invalid periods:\n%s", out)
			}
			if strings.Contains(buf.String(), SectionFailedMarker) {
				t.Errorf("section failed to render:\n%s", out)
			}
			if p, ok := content["periods"].([]any); ok && len(p) == 3 && strings.Count(out, "hm-pricing__period-label") != 3 {
				t.Errorf("three periods should render three switch labels:\n%s", out)
			}
			if strings.Contains(out, "<script") || strings.Contains(out, "style=") {
				t.Errorf("script or inline style rendered:\n%s", out)
			}
		})
	}
}

func TestPricingPeriodsMarkup(t *testing.T) {
	t.Parallel()
	e := newTestEngine(t, Options{})
	v := minimalView()
	v.Sections = []Section{{ID: "sec-pm", Type: "pricing", Content: map[string]any{
		"periods": []any{map[string]any{"key": "month", "label": "Monthly"}, map[string]any{"key": "year", "label": "Yearly"}},
		"tiers": []any{
			map[string]any{"name": "A", "price": 5.0, "currency": "$", "prices": []any{map[string]any{"period": "year", "price": 50.0}}},
			map[string]any{"name": "B", "price": nil},
		},
		"matrix": map[string]any{"rows": []any{map[string]any{"feature": "F", "values": []any{"yes"}}}},
	}}}
	var buf bytes.Buffer
	if err := e.RenderPage(&buf, v); err != nil {
		t.Fatal(err)
	}
	out := mainInner(t, buf.String())
	for _, want := range []string{
		`<fieldset class="hm-pricing__periods"><legend`,
		`name="sec-pm-period" id="sec-pm-period-0" checked`,
		`id="sec-pm-period-1">`,
		`hm-pricing__price--p1`, `hm-pricing__price--p2`,
		`<th scope="col">A</th>`, `<th scope="row"`,
		`hm-pricing__mark--yes`, `Included`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// Tier A: month falls back to the tier price, year uses the period price.
	if !strings.Contains(out, `>5</span>`) || !strings.Contains(out, `>50</span>`) {
		t.Errorf("fallback or period price missing:\n%s", out)
	}
	// Tier B has no price at all: Custom in both periods; the short row leaves one empty cell.
	if strings.Count(out, ">Custom<") != 2 || !strings.Contains(out, `</td><td></td>`) {
		t.Errorf("custom text or empty matrix cell missing:\n%s", out)
	}
}

func TestPricingMatrixGroupsAreRowGroups(t *testing.T) {
	t.Parallel()
	e := newTestEngine(t, Options{})
	row := func(f, g string) any {
		r := map[string]any{"feature": f, "values": []any{"yes"}}
		if g != "" {
			r["group"] = g
		}
		return r
	}
	v := minimalView()
	v.Sections = []Section{{ID: "sec-g", Type: "pricing", Content: map[string]any{
		"tiers":  []any{map[string]any{"name": "A", "price": 1.0}},
		"matrix": map[string]any{"rows": []any{row("f1", "G"), row("f2", "G"), row("f3", ""), row("f4", "G")}},
	}}}
	var buf bytes.Buffer
	if err := e.RenderPage(&buf, v); err != nil {
		t.Fatal(err)
	}
	out := mainInner(t, buf.String())
	if strings.Contains(out, "colgroup") {
		t.Errorf("group header still uses colgroup:\n%s", out)
	}
	// G, then an ungrouped body, then G again: three bodies, the group header
	// repeated after the ungrouped row.
	if strings.Count(out, "<tbody>") != 3 || strings.Count(out, "</tbody>") != 3 || strings.Count(out, `<th scope="rowgroup" colspan="2">G</th>`) != 2 {
		t.Errorf("group bodies wrong:\n%s", out)
	}
}
