package render

import (
	"io/fs"
	"os"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
)

// wrapperDoc is one v1-shaped section (a section container with a single
// component): the shape that goes through the theme's `section` partial.
func wrapperDoc() *builder.Doc {
	return &builder.Doc{V: 2, Nodes: []*builder.Node{{ID: "row", T: "container", P: map[string]any{"tag": "section"}, C: []*builder.Node{
		{ID: "intro", T: "component", P: map[string]any{"type": "content", "content": map[string]any{"body": "<p>wrapped body</p>"}}},
	}}}}
}

// The documented override of partials/section.html (docs/site/themes/sections.md,
// "Change the section wrapper"): the theme's own element replaces
// <section class="hm-section ...">, and hmsec keeps the editor markers on it.
func TestSectionPartialOverrideKeepsMarkers(t *testing.T) {
	layers := []fs.FS{os.DirFS("testdata/themes/section-wrapper")}
	for _, canvas := range []bool{false, true} {
		m := mainInner(t, renderDoc(t, layers, wrapperDoc(), canvas))
		if !strings.Contains(m, "wrapped body") {
			t.Fatalf("canvas=%v: section body missing:\n%s", canvas, m)
		}
		if strings.Contains(m, `class="hm-section`) {
			t.Errorf("canvas=%v: default wrapper still printed:\n%s", canvas, m)
		}
		if n := strings.Count(m, `data-hm-section="intro"`); n != 1 {
			t.Errorf("canvas=%v: want one data-hm-section marker, got %d:\n%s", canvas, n, m)
		}
		if !strings.Contains(m, `<div class="content-area" id="intro" data-hm-section="intro" data-hm-type="content">`) {
			t.Errorf("canvas=%v: markers not on the theme's element:\n%s", canvas, m)
		}
	}
}
