package wpimport

import (
	"strings"
	"testing"
)

// A widget without a block of its own keeps its text. Names an editor sees,
// default button texts of a post list and default texts of add-ons are no
// content: a visitor never read them, or not without the list.
func TestElementorEditorTextStaysOut(t *testing.T) {
	const slide = `{"id":"k%","elType":"container","settings":{"content_width":"full"},"elements":[{"id":"t%","elType":"widget","widgetType":"text-editor","settings":{"editor":"<p>Garden tools %</p>"},"elements":[]}]}`
	w := func(typ, set, kids string) string {
		return `[{"id":"a1","elType":"widget","widgetType":"` + typ + `","settings":` + set + `,"elements":[` + kids + `]}]`
	}
	for _, c := range []struct {
		name, data string
		keep, out  []string
	}{
		{"nested carousel", w("nested-carousel", `{"carousel_name":"Checklist Carousel","carousel_items":[{"slide_title":"Slide #1"},{"slide_title":"Slide #2"}]}`,
			strings.ReplaceAll(slide, "%", "1")+`,`+strings.ReplaceAll(slide, "%", "2")), []string{"Garden tools 1", "Garden tools 2"}, []string{"Slide #", "Carousel"}},
		{"testimonial carousel", w("testimonial-carousel", `{"slides_name":"Slides","slides":[{"content":"Back in a day","name":"Sam","title":"Owner"}]}`, ""), []string{"Back in a day", "Sam", "Owner"}, []string{"Slides"}},
		{"posts", w("posts", `{"classic_read_more_text":"Read More \u00bb","pagination_prev_label":"&laquo; Previous","pagination_next_label":"Older jobs","text":"Load More","load_more_no_posts_custom_message":"No more posts to show"}`, ""), []string{"Older jobs"}, []string{"Read More", "Previous", "Load More", "No more posts"}},
		{"loop grid", w("loop-grid", `{"text":"Load More","nothing_found_message_text":"Nothing here","load_more_no_posts_custom_message":"No more posts to show"}`, ""), nil, []string{"Load More", "Nothing here", "No more posts"}},
		{"loop carousel", w("loop-carousel", `{"content_width":"full","template_id":"7"}`, ""), nil, []string{"full"}},
		{"menu", w("nav-menu", `{"menu_name":"Main"}`, ""), nil, []string{"Main"}},
		{"add-on defaults", w("price-box", `{"title":"Full service","tooltip_content":"I am a tooltip","ha_cmc_text":"Cursor text","message_typo_font_family":"Poppins","content_width":"full"}`, ""), []string{"Full service"}, []string{"tooltip", "Cursor", "Poppins", ">full<"}},
	} {
		got := mustJSON(t, elTestMapOrEmpty(t, c.data))
		got = strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(got)
		for _, k := range c.keep {
			if !strings.Contains(got, k) {
				t.Errorf("%s: %q is gone: %s", c.name, k, got)
			}
		}
		for _, o := range c.out {
			if strings.Contains(got, o) {
				t.Errorf("%s: %q is shown: %s", c.name, o, got)
			}
		}
	}
}

func elTestMapOrEmpty(t *testing.T, data string) any {
	t.Helper()
	els, err := parseElementorData(data)
	if err != nil {
		t.Fatal(err)
	}
	if res := elementorLayout(els, RouteJSON, "1", layoutEnv{}); res.Doc != nil {
		return res.Doc.Nodes
	}
	return nil
}
