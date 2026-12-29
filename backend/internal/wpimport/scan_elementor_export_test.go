package wpimport

import (
	"strings"
	"testing"
)

// Over the site's address an Elementor page is read from its rendered HTML and
// loses part of its layout; the export file holds Elementor's own data. The
// scan says so, with the steps in WordPress, only when such pages exist.
func TestScanSuggestsExportFileForElementorPages(t *testing.T) {
	soup := `<div data-elementor-type="wp-page"><section class="elementor-section"><div class="elementor-container"><div class="elementor-column"><div class="elementor-widget-wrap"><div class="elementor-element elementor-widget elementor-widget-heading"><div class="elementor-widget-container"><h2 class="elementor-heading-title">Hello</h2></div></div></div></div></div></section></div>`
	data := `[{"id":"a1","elType":"section","settings":{},"elements":[{"id":"b2","elType":"column","settings":{},"elements":[{"id":"c3","elType":"widget","widgetType":"heading","settings":{"title":"Hello"}}]}]}]`
	advice := func(r *Report) string {
		for _, w := range r.Warnings {
			if strings.Contains(w, "export file") && strings.Contains(w, "Elementor") {
				return w
			}
		}
		return ""
	}

	rest := &Dump{Items: []Item{
		{ID: "1", Type: "page", Status: "publish", Title: "Events", Content: soup},
		{ID: "2", Type: "page", Status: "publish", Title: "Catering", Content: soup},
		{ID: "3", Type: "post", Status: "publish", Title: "News", Content: soup},
	}}
	w := advice(Scan(rest, "rest"))
	for _, want := range []string{"2 Elementor pages are read from how the site shows them", "Tools > Export", "All content", `"From an export file"`} {
		if !strings.Contains(w, want) {
			t.Errorf("advice %q lacks %q", w, want)
		}
	}

	one := &Dump{Items: []Item{{ID: "1", Type: "page", Status: "publish", Title: "Events", Content: soup}}}
	if w := advice(Scan(one, "rest")); !strings.HasPrefix(w, "1 Elementor page is read") {
		t.Errorf("one page: %q", w)
	}

	// From an export file the layout is Elementor's own: no advice.
	file := &Dump{RawBodies: true, Items: []Item{{ID: "1", Type: "page", Status: "publish", Title: "Events", Content: "x",
		Meta: map[string]string{elementorDataKey: data, elementorEditModeKey: "builder"}}}}
	if w := advice(Scan(file, "wxr")); w != "" {
		t.Errorf("export file: %q", w)
	}
	// No Elementor page, no advice.
	plain := &Dump{Items: []Item{{ID: "1", Type: "page", Status: "publish", Title: "About", Content: "<p>Just text.</p>"}}}
	if w := advice(Scan(plain, "rest")); w != "" {
		t.Errorf("no Elementor: %q", w)
	}
}
