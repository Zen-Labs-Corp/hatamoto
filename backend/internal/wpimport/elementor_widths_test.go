package wpimport

import (
	"testing"
)

// elRESTColumns is a rendered Elementor section with one heading per column:
// classes are the column classes (elementor-col-NN), ids the data-ids.
func elRESTColumns(ids, classes []string) string {
	h := `<div class="elementor elementor-73"><section class="elementor-section elementor-top-section elementor-element elementor-element-5ec7101" data-id="5ec7101" data-element_type="section"><div class="elementor-container elementor-column-gap-default">`
	for i, id := range ids {
		h += `<div class="elementor-column ` + classes[i] + ` elementor-top-column elementor-element elementor-element-` + id + `" data-id="` + id + `" data-element_type="column"><div class="elementor-widget-wrap elementor-element-populated">` +
			`<div class="elementor-element elementor-element-` + id + `0 elementor-widget elementor-widget-heading" data-id="` + id + `0" data-element_type="widget" data-widget_type="heading.default"><div class="elementor-widget-container"><h2 class="elementor-heading-title">Column ` + id + `</h2></div></div></div></div>`
	}
	return h + `</div></section></div>`
}

// elRESTGTC maps rendered HTML (and its page stylesheet) and returns the
// grid columns of the first row.
func elRESTGTC(t *testing.T, html, css string) string {
	t.Helper()
	els, err := elementorFromHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	applyElementorCSS(els, css)
	res := elTestMap(t, els, layoutEnv{})
	if res.Doc == nil {
		t.Fatalf("no doc: %q", res.Note)
	}
	cols := elTestFind(res, "columns")
	if len(cols) == 0 {
		t.Fatalf("no columns: %v", elTestKinds(res))
	}
	return cols[0].S["base"]["gtc"]
}

// Over the site's address the column class gives the split the owner chose
// from the section's structures (66 and 33), and the page stylesheet gives a
// width dragged by hand. Both came out as equal columns.
func TestElementorRESTKeepsColumnWidths(t *testing.T) {
	if got := elRESTGTC(t, elRESTColumns([]string{"c1a2b3c", "c4d5e6f"}, []string{"elementor-col-66", "elementor-col-33"}), ""); got != "2fr 1fr" {
		t.Errorf("66/33 columns: gtc %q, want 2fr 1fr", got)
	}
	css := `.elementor-73 .elementor-element.elementor-element-5ec7101{padding:0px;}` +
		`@media(min-width:768px){.elementor-73 .elementor-element.elementor-element-c1a2b3c{width:75%;}.elementor-73 .elementor-element.elementor-element-c4d5e6f{width:25%;}}` +
		`@media(max-width:767px){.elementor-73 .elementor-element.elementor-element-c1a2b3c{width:50%;}}`
	if got := elRESTGTC(t, elRESTColumns([]string{"c1a2b3c", "c4d5e6f"}, []string{"elementor-col-50", "elementor-col-50"}), css); got != "3fr 1fr" {
		t.Errorf("columns dragged to 75/25: gtc %q, want 3fr 1fr", got)
	}
}

// A row of containers keeps their --width from the page stylesheet.
func TestElementorRESTKeepsContainerWidths(t *testing.T) {
	child := func(id, text string) string {
		return `<div class="elementor-element elementor-element-` + id + ` e-con-full e-flex e-con e-child" data-id="` + id + `" data-element_type="container">` +
			`<div class="elementor-element elementor-element-` + id + `1 elementor-widget elementor-widget-heading" data-id="` + id + `1" data-element_type="widget" data-widget_type="heading.default"><div class="elementor-widget-container"><h2 class="elementor-heading-title">` + text + `</h2></div></div></div>`
	}
	html := `<div class="elementor elementor-73"><div class="elementor-element elementor-element-5db44fe e-con-boxed e-flex e-con e-parent" data-id="5db44fe" data-element_type="container"><div class="e-con-inner">` +
		child("b1fbc20", "Holiday hours") + child("c3cb2a6", "Christmas cakes") + `</div></div></div>`
	css := `.elementor-73 .elementor-element.elementor-element-5db44fe{--display:flex;--flex-direction:row;}` +
		`@media(min-width:768px){.elementor-73 .elementor-element.elementor-element-b1fbc20{--width:75%;}.elementor-73 .elementor-element.elementor-element-c3cb2a6{--width:25%;}}`
	if got := elRESTGTC(t, html, css); got != "3fr 1fr" {
		t.Errorf("containers at 75/25: gtc %q, want 3fr 1fr", got)
	}
}

// From an export file, a width dragged by hand is _inline_size; _column_size
// keeps the section's default split.
func TestElementorKeepsDraggedColumnWidths(t *testing.T) {
	doc := `[{"id":"s1","elType":"section","settings":{"structure":"20"},"elements":[` +
		`{"id":"c1","elType":"column","settings":{"_column_size":50,"_inline_size":75},"elements":[{"id":"w1","elType":"widget","widgetType":"heading","settings":{"title":"Wide"},"elements":[]}]},` +
		`{"id":"c2","elType":"column","settings":{"_column_size":50,"_inline_size":25},"elements":[{"id":"w2","elType":"widget","widgetType":"heading","settings":{"title":"Narrow"},"elements":[]}]}]}]`
	res := elTestLayout(t, doc, layoutEnv{})
	cols := elTestFind(res, "columns")
	if len(cols) != 1 || cols[0].S["base"]["gtc"] != "3fr 1fr" {
		t.Fatalf("columns %+v", cols)
	}
}
