package render

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
)

// A rich text block of a builder layout holds internal links as
// <a data-entity-id>, like a page body: the href it was saved with is a
// snapshot, and the page's current path is swapped in at render.
func TestRenderRewritesEntityLinksInBuilderRichText(t *testing.T) {
	t.Parallel()
	doc := &builder.Doc{V: 2, Nodes: []*builder.Node{{ID: "sec", T: "container", P: map[string]any{"tag": "section"}, C: []*builder.Node{
		{ID: "r1", T: "richtext", P: map[string]any{"html": `<p>Read the <a data-entity-id="t1" href="/visit-us/">visit us page</a> or <a href="/menu/">the menu</a>.</p>`}},
		{ID: "r2", T: "richtext", P: map[string]any{"html": `<ul><li><a data-entity-id="t2" href="/contact/">Ask about group bookings</a></li></ul>`}},
	}}}}
	v := minimalView()
	v.EntityLinks = map[string]string{"t1": "/find-us/", "t2": "/get-in-touch/"}
	out := renderDocView(t, v, doc, false)
	for _, want := range []string{`href="/find-us/">visit us page</a>`, `href="/get-in-touch/">Ask about group bookings</a>`, `href="/menu/"`} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %s", want)
		}
	}
	for _, stale := range []string{`/visit-us/`, `/contact/`} {
		if strings.Contains(out, stale) {
			t.Errorf("stale href %s survived", stale)
		}
	}
}
