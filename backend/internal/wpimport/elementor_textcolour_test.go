package wpimport

import (
	"testing"
)

// A heading and a text over a section's photo are usually white in Elementor
// (title_color, text_color). They took the theme's dark text colour instead.
func TestElementorKeepsTextColours(t *testing.T) {
	doc := `[{"id":"s1","elType":"section","settings":{"background_background":"classic","background_color":"#1b1b1f"},"elements":[{"id":"c1","elType":"column","settings":{"_column_size":100},"elements":[` +
		`{"id":"h1","elType":"widget","widgetType":"heading","settings":{"title":"Come behind the counter","header_size":"h1","align":"center","title_color":"#FFFFFF"},"elements":[]},` +
		`{"id":"t1","elType":"widget","widgetType":"text-editor","settings":{"editor":"<p>Saturday tours at 8 am.</p>","text_color":"rgba(255,255,255,0.8)","align":"center"},"elements":[]},` +
		`{"id":"h2","elType":"widget","widgetType":"heading","settings":{"title":"Accent heading","__globals__":{"title_color":"globals/colors?id=accent"}},"elements":[]},` +
		`{"id":"h3","elType":"widget","widgetType":"heading","settings":{"title":"Plain heading"},"elements":[]}]}]}]`
	res := elTestLayout(t, doc, layoutEnv{palette: map[string]string{"#112233": "primary"}})
	if res.Doc == nil {
		t.Fatalf("no doc: %q", res.Note)
	}
	want := map[string]string{"el-h1": "#ffffff", "el-t1": "#ffffffcc", "el-h2": "accent", "el-h3": ""}
	for id, c := range want {
		n := nodeByID(res.Doc.Nodes, id)
		if n == nil {
			t.Fatalf("no node %s", id)
		}
		if got := n.S["base"]["color"]; got != c {
			t.Errorf("%s colour %q, want %q (style %v)", id, got, c, n.S)
		}
	}
	if h := nodeByID(res.Doc.Nodes, "el-h1"); h.S["base"]["ta"] != "center" {
		t.Errorf("the heading lost its alignment: %v", h.S)
	}
}
