package wpimport

import (
	"os"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
)

// testdata/elementor/catering-data.json is the _elementor_data of a page made
// with Elementor 4.4 on a WordPress 7.2 test site (boxed sections, a centred
// heading, a text widget centred by an inline style, a centred large button),
// read from its WXR export. page-rest-events.html and post-34.css are the
// rendered body of another page of that site (a boxed row of two containers)
// as the REST API returns it, and the stylesheet Elementor wrote for it.

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/elementor/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func nodeByID(nodes []*builder.Node, id string) *builder.Node {
	for _, n := range nodes {
		if n.ID == id {
			return n
		}
		if f := nodeByID(n.C, id); f != nil {
			return f
		}
	}
	return nil
}

func TestElementorBoxedSectionsAndAlignment(t *testing.T) {
	res := elTestLayout(t, readFixture(t, "catering-data.json"), layoutEnv{})
	if res.Doc == nil {
		t.Fatalf("no doc: %q", res.Note)
	}
	// Every top-level section is boxed at the site width, like the header.
	for _, top := range res.Doc.Nodes {
		b := top.S["base"]
		if b["maxw"] != "container" || b["ml"] != "auto" || b["mr"] != "auto" || b["pl"] != "space-6" || b["pr"] != "space-6" {
			t.Errorf("section %s style %v, want the site width box", top.ID, top.S)
		}
	}
	if h := nodeByID(res.Doc.Nodes, "el-7614cbb"); h == nil || h.S["base"]["ta"] != "center" {
		t.Errorf("centred heading = %+v", h)
	}
	if r := nodeByID(res.Doc.Nodes, "el-12a4a5b"); r == nil || !strings.Contains(r.P["html"].(string), `class="has-text-align-center"`) {
		t.Errorf("text centred by an inline style = %+v", r)
	}
	if b := nodeByID(res.Doc.Nodes, "el-a40960a"); b == nil || b.T != "button" || b.S["base"]["as"] != "center" {
		t.Errorf("centred button = %+v", b)
	}

	// A full-width section stays full width; a section with a background
	// keeps it across the window and boxes an inner container.
	full := `[{"id":"f1","elType":"section","settings":{"layout":"full_width"},"elements":[{"id":"f2","elType":"column","settings":{"_column_size":100},"elements":[{"id":"f3","elType":"widget","widgetType":"heading","settings":{"title":"Edge to edge","align_mobile":"right"},"elements":[]}]}]},
	 {"id":"g1","elType":"container","settings":{"content_width":"full"},"elements":[{"id":"g3","elType":"widget","widgetType":"heading","settings":{"title":"Full container"},"elements":[]}]},
	 {"id":"h1","elType":"container","settings":{"background_color":"#f4ead8"},"elements":[{"id":"h3","elType":"widget","widgetType":"button","settings":{"text":"Go","align":"justify"},"elements":[]}]}]`
	res = elTestLayout(t, full, layoutEnv{})
	if res.Doc == nil || len(res.Doc.Nodes) != 3 {
		t.Fatalf("doc %+v", res.Doc)
	}
	for _, n := range res.Doc.Nodes[:2] {
		if _, boxed := n.S["base"]["maxw"]; boxed {
			t.Errorf("full-width %s boxed: %v", n.ID, n.S)
		}
	}
	if h := nodeByID(res.Doc.Nodes, "el-f3"); h == nil || h.S["sm"]["ta"] != "right" || h.S["base"] != nil {
		t.Errorf("mobile-only alignment = %+v", h)
	}
	bg := res.Doc.Nodes[2]
	if bg.S["base"]["bg"] != "#f4ead8" || bg.S["base"]["maxw"] != "" || len(bg.C) != 1 || bg.C[0].S["base"]["maxw"] != "container" {
		t.Errorf("container with a background: %+v / %+v", bg.S, bg.C[0])
	}
	if b := nodeByID(res.Doc.Nodes, "el-h3"); b == nil || b.S["base"]["as"] != "stretch" {
		t.Errorf("justified button = %+v", b)
	}
}

// Over REST the rendered markup says neither the direction of a container nor
// a heading's alignment; the page's Elementor stylesheet does.
func TestElementorRESTReadsThePageStylesheet(t *testing.T) {
	els, err := elementorFromHTML(readFixture(t, "page-rest-events.html"))
	if err != nil {
		t.Fatal(err)
	}
	applyElementorCSS(els, readFixture(t, "post-34.css"))
	res := elTestMap(t, els, layoutEnv{})
	if res.Doc == nil || len(res.Doc.Nodes) != 1 {
		t.Fatalf("doc %+v", res.Doc)
	}
	row := res.Doc.Nodes[0]
	if row.T != "columns" || len(row.C) != 2 {
		t.Fatalf("the Events row is %s with %d children, want two columns", row.T, len(row.C))
	}
	if row.S["base"]["maxw"] != "container" {
		t.Errorf("boxed row style %v", row.S)
	}

	// Without the stylesheet the row stays stacked, as before.
	els, _ = elementorFromHTML(readFixture(t, "page-rest-events.html"))
	if res := elTestMap(t, els, layoutEnv{}); res.Doc.Nodes[0].T == "columns" {
		t.Errorf("row without a stylesheet: %s", res.Doc.Nodes[0].T)
	}

	// The alignment classes of a rendered button are read like its settings.
	els, err = elementorFromHTML(`<div class="elementor elementor-9"><div class="elementor-element elementor-element-a40960a elementor-align-center elementor-mobile-align-justify elementor-widget elementor-widget-button" data-id="a40960a" data-element_type="widget" data-widget_type="button.default"><div class="elementor-widget-container"><div class="elementor-button-wrapper"><a class="elementor-button" href="/contact/"><span class="elementor-button-text">Order catering</span></a></div></div></div></div>`)
	if err != nil {
		t.Fatal(err)
	}
	res = elTestMap(t, els, layoutEnv{})
	if b := nodeByID(res.Doc.Nodes, "el-a40960a"); b == nil || b.S["base"]["as"] != "center" || b.S["sm"]["as"] != "stretch" {
		t.Errorf("rendered button = %+v", b)
	}
}

// The classic editor centres a paragraph with an inline style, which the rich
// text sanitiser drops; the WordPress class that does the same is kept.
func TestConvertKeepsInlineTextAlignAsClass(t *testing.T) {
	got := Convert(`<p style="text-align: center;">Open every day</p><h2 style="TEXT-ALIGN:right" class="x">Hours</h2><p style="color:red">Plain</p><p class="has-text-align-center" style="text-align:center">Once</p>`, false).HTML
	for _, want := range []string{`<p style="text-align: center;" class="has-text-align-center">Open every day</p>`, `class="x has-text-align-right"`, `<p style="color:red">Plain</p>`, `<p class="has-text-align-center" style="text-align:center">Once</p>`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}
