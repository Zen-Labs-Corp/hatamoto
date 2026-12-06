package wpimport

import (
	"os"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/jsonx"

	"golang.org/x/net/html"
)

// checkElementorDoc fails when a produced layout is not a valid builder doc.
func checkElementorDoc(t *testing.T, els []elElement, route string) {
	t.Helper()
	res := elementorLayout(els, route, "1", layoutEnv{})
	if res.Doc == nil {
		return
	}
	b, err := jsonx.Marshal(res.Doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := builder.Parse(b); err != nil {
		t.Fatal(err)
	}
}

func addElementorFixtures(f *testing.F) {
	for _, name := range []string{"elementor.wxr.xml", "page-rest-containers.html", "page-rest-sections.html"} {
		if b, err := os.ReadFile("testdata/elementor/" + name); err == nil {
			f.Add(string(b))
		}
	}
}

// FuzzElementorJSON feeds arbitrary _elementor_data: it must never panic and
// any layout made from it must be a valid builder doc.
func FuzzElementorJSON(f *testing.F) {
	addElementorFixtures(f)
	f.Add(`[{"id":"a","elType":"widget","widgetType":"heading","settings":{"title":"x"}}]`)
	f.Add("[]")
	f.Add("{}")
	f.Add(strings.Repeat("[", 200))
	f.Add(`[{"id":1,"elType":[],"settings":"x","elements":{"a":1}}]`)
	f.Fuzz(func(t *testing.T, doc string) {
		els, err := parseElementorData(doc)
		if err != nil {
			return
		}
		checkElementorDoc(t, els, RouteJSON)
	})
}

// FuzzElementorHTML feeds arbitrary rendered pages to the HTML reader.
func FuzzElementorHTML(f *testing.F) {
	addElementorFixtures(f)
	f.Add(`<div data-element_type="widget" data-widget_type="heading.default"><h2>x</h2></div>`)
	f.Add("")
	f.Add(strings.Repeat("<div class=\"elementor-element\">", 200))
	f.Fuzz(func(t *testing.T, doc string) {
		els, err := elementorFromHTML(doc)
		if err != nil {
			return
		}
		checkElementorDoc(t, els, RouteHTML)
	})
}

// hasWidgetWrapper reports whether the markup still has an element carrying
// the Elementor widget wrapper class (the words as plain text do not count).
func hasWidgetWrapper(markup string) bool {
	root, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		return false
	}
	var walk func(n *html.Node) bool
	walk = func(n *html.Node) bool {
		if n.Type == html.ElementNode {
			for _, a := range n.Attr {
				if a.Key == "class" && slices.Contains(strings.Fields(a.Val), "elementor-widget-container") {
					return true
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if walk(c) {
				return true
			}
		}
		return false
	}
	return walk(root)
}

// FuzzElementorUnwrap feeds arbitrary bodies to the converter: no panic, and
// no Elementor widget wrapper element survives in the output.
func FuzzElementorUnwrap(f *testing.F) {
	addElementorFixtures(f)
	f.Add(`<div class="elementor-widget-container"><p>x</p></div>`)
	f.Add(`<div class="elementor-widget-container"><div class="elementor-widget-container">x</div></div>`)
	f.Fuzz(func(t *testing.T, doc string) {
		if got := Convert(doc, false).HTML; hasWidgetWrapper(got) {
			t.Fatalf("wrapper kept: %q", got)
		}
	})
}
