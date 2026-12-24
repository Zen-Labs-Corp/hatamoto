package wpimport

import (
	"slices"
	"strings"
	"testing"
)

// Elementor switched on with no page built in it: the scan names no page
// builder. Once a page uses it, the line comes back.
func TestScanElementorOnlyWhenAPageUsesIt(t *testing.T) {
	plain := []Item{{ID: "1", Type: "page", Status: "publish", Title: "About", Content: "<p>Just text.</p>"}}
	d := &Dump{Detect: Detection{Namespaces: []string{"wp/v2", "elementor/v1", "elementor-ai/v1"}}, Items: plain}
	r := Scan(d, "rest")
	if len(r.PageBuilders) != 0 {
		t.Errorf("installed only: PageBuilders = %q, want none", r.PageBuilders)
	}
	if strings.Contains(r.Summary(), "Page builders") {
		t.Errorf("installed only: text report names a page builder:\n%s", r.Summary())
	}
	d.Items = append(d.Items, Item{ID: "2", Type: "page", Status: "publish", Title: "Events",
		Content: `<div data-elementor-type="wp-page" class="elementor elementor-2"><section class="elementor-section"><div class="elementor-widget-container"><h2>Hi</h2></div></section></div>`})
	if r := Scan(d, "rest"); !slices.Equal(r.PageBuilders, []string{"Elementor"}) {
		t.Errorf("one Elementor page: PageBuilders = %q, want Elementor", r.PageBuilders)
	}
}

func TestScanElementorClassification(t *testing.T) {
	data := `[{"id":"a1","elType":"section","settings":{},"elements":[{"id":"b2","elType":"column","settings":{},"elements":[{"id":"c3","elType":"widget","widgetType":"heading","settings":{"title":"Hello"}}]}]}]`
	soup := `<div data-elementor-type="wp-page"><section class="elementor-section"><div class="elementor-container"><div class="elementor-column"><div class="elementor-widget-wrap"><div class="elementor-element elementor-widget elementor-widget-heading"><div class="elementor-widget-container"><h2 class="elementor-heading-title">Hello</h2></div></div></div></div></div></section></div>`
	d := &Dump{
		RawBodies: true,
		Items: []Item{
			{ID: "1", Type: "page", Status: "publish", Title: "Data", Content: "x", Meta: map[string]string{elementorDataKey: data, elementorEditModeKey: "builder"}},
			{ID: "2", Type: "page", Status: "publish", Title: "Rendered", Content: soup},
			{ID: "3", Type: "post", Status: "publish", Title: "Post", Content: soup},
			{ID: "4", Type: "page", Status: "publish", Title: "Plain", Content: "Just text."},
			{ID: "5", Type: "page", Status: "publish", Title: "Phone banner", Content: "x", Meta: map[string]string{elementorDataKey: strings.Replace(data, `"settings":{}`, `"settings":{"hide_mobile":"hidden-mobile"}`, 1), elementorEditModeKey: "builder"}},
		},
	}
	r := Scan(d, "test")
	if !slices.Equal(r.PageBuilders, []string{"Elementor"}) {
		t.Errorf("PageBuilders = %v", r.PageBuilders)
	}
	reason := map[string]string{}
	for _, n := range r.LowFidelity {
		reason[n.ID] = n.Reason
	}
	for id, want := range map[string]string{
		"1": "Elementor: layout kept as a builder layout",
		"2": "Elementor: layout rebuilt from the finished page, compare it with the old one",
		"3": "Elementor: text kept as clean HTML (no builder on this type)",
		"5": deviceRowsReason,
	} {
		if !strings.Contains(reason[id], want) {
			t.Errorf("item %s: reason %q lacks %q", id, reason[id], want)
		}
	}
	if _, ok := reason["4"]; ok {
		t.Error("a plain page must not be listed")
	}
	if strings.Contains(reason["1"], deviceRowsReason) {
		t.Errorf("item 1 has no device-only element: %q", reason["1"])
	}
	if f := r.Fidelity; f.High != 1 || f.Low != 0 || f.Medium != 4 {
		t.Errorf("Fidelity = %+v", f)
	}
}
