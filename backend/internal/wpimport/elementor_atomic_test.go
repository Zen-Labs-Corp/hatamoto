package wpimport

import (
	"strings"
	"testing"
)

// Elementor 4 wraps every setting of its new elements in {"$$type","value"}.
func TestElementorAtomicElements(t *testing.T) {
	const data = `[{"id":"f1","elType":"e-flexbox","settings":{"classes":{"$$type":"classes","value":["e-f1"]}},"styles":{"e-f1":{"id":"e-f1","type":"class","variants":[{"meta":{"breakpoint":"desktop","state":null},"props":{"flex-direction":{"$$type":"string","value":"column"}}}]}},"elements":[` +
		`{"id":"a1","elType":"widget","widgetType":"e-heading","settings":{"tag":{"$$type":"string","value":"h1"},"title":{"$$type":"escaped-html","value":"Kettles &amp; urns"}},"elements":[]},` +
		`{"id":"a2","elType":"widget","widgetType":"e-heading","settings":{"title":{"$$type":"html-v3","value":{"content":{"$$type":"string","value":"Second"},"children":[]}}},"elements":[]},` +
		`{"id":"a3","elType":"widget","widgetType":"e-paragraph","settings":{"paragraph":{"$$type":"escaped-html","value":"Fixed the same day"}},"elements":[]},` +
		`{"id":"a4","elType":"widget","widgetType":"e-button","settings":{"text":{"$$type":"escaped-html","value":"Book now"},"link":{"$$type":"link","value":{"destination":{"$$type":"url","value":"https://old.example.test/contact/"},"isTargetBlank":{"$$type":"boolean","value":true}}}},"elements":[]},` +
		`{"id":"a5","elType":"widget","widgetType":"e-button","settings":{"text":{"$$type":"escaped-html","value":"Opens a popup"},"link":{"$$type":"link","value":{"destination":{"$$type":"dynamic","value":{"name":"popup"}}}}},"elements":[]},` +
		`{"id":"d1","elType":"e-div-block","settings":[],"elements":[{"id":"a6","elType":"widget","widgetType":"e-image","settings":{"image":{"$$type":"image","value":{"src":{"$$type":"image-src","value":{"id":null,"url":{"$$type":"url","value":"https://cdn.example.test/k.jpg"}}}}}},"elements":[]}]},` +
		`{"id":"a7","elType":"widget","widgetType":"e-component","settings":{"component_instance":{"$$type":"component-instance","value":{"component_id":{"$$type":"number","value":193},"overrides":{"$$type":"overrides","value":[{"$$type":"override","value":{"override_key":"prop-1","override_value":{"$$type":"escaped-html","value":"Our services"}}}]}}}},"elements":[]}]}]`
	res := elTestLayout(t, data, layoutEnv{})
	got := strings.ReplaceAll(mustJSON(t, res.Doc.Nodes), `\u0026`, "&")
	for _, w := range []string{`"level":1`, `Kettles & urns`, `Second`, `Fixed the same day`, `"text":"Book now"`, `"href":"https://old.example.test/contact/"`, `"target":"_blank"`, `Opens a popup`, `https://cdn.example.test/k.jpg`, `Our services`, `"dir":"column"`} {
		if !strings.Contains(got, w) {
			t.Errorf("lost %s in %s", w, got)
		}
	}
	if strings.Contains(got, "$$type") || strings.Contains(got, "prop-1") {
		t.Errorf("internals on the page: %s", got)
	}
}

func TestElementorNestedAccordionAndTabs(t *testing.T) {
	child := func(id, text string) string {
		return `{"id":"` + id + `","elType":"container","settings":{},"elements":[{"id":"w` + id + `","elType":"widget","widgetType":"text-editor","settings":{"editor":"<p>` + text + `</p>"},"elements":[]}]}`
	}
	res := elTestLayout(t, `[{"id":"k1","elType":"container","settings":{"content_width":"full"},"elements":[`+
		`{"id":"n1","elType":"widget","widgetType":"nested-accordion","settings":{"items":[{"_id":"i1","item_title":"How long?"},{"_id":"i2","item_title":"How much?"}]},"elements":[`+child("c1", "One hour.")+`,`+child("c2", "Ask us.")+`]},`+
		`{"id":"n2","elType":"widget","widgetType":"nested-tabs","settings":{"tabs":[{"_id":"t1","tab_title":"Electric"},{"_id":"t2","tab_title":"Stovetop"}]},"elements":[`+child("c3", "Elements.")+`,`+child("c4", "Whistles.")+`]}]}]`, layoutEnv{})
	k := res.Doc.Nodes[0].C
	if len(k) != 2 || k[0].T != "accordion" || k[1].T != "tabs" || len(res.Dropped) != 0 {
		t.Fatalf("nodes = %s, dropped %v", mustJSON(t, k), res.Dropped)
	}
	for i, w := range []struct{ title, text string }{{"How long?", "One hour."}, {"How much?", "Ask us."}} {
		if it := k[0].C[i]; it.P["title"] != w.title || !strings.Contains(mustJSON(t, it.C), w.text) {
			t.Errorf("item %d = %s", i, mustJSON(t, it))
		}
	}
	if it := k[1].C[1]; it.P["label"] != "Stovetop" || !strings.Contains(mustJSON(t, it.C), "Whistles.") {
		t.Errorf("tab = %s", mustJSON(t, it))
	}
}

// The settings of an add-on widget hold file addresses next to its words.
func TestElementorHarvestLeavesAddressesOut(t *testing.T) {
	res := elTestLayout(t, `[{"id":"k1","elType":"container","settings":{},"elements":[{"id":"p1","elType":"widget","widgetType":"tp-process-steps","settings":{"loop_content":[{"_id":"s1","loop_title":"Keep it running","loop_image_content":{"url":"https://old.example.test/wp-content/uploads/a.jpg","id":4},"loop_image_text":"https://old.example.test/wp-content/uploads/b.jpg","button_text":"See https://example.test for more"}]},"elements":[]}]}]`, layoutEnv{})
	got := mustJSON(t, res.Doc.Nodes)
	if !strings.Contains(got, "Keep it running") || !strings.Contains(got, "for more") {
		t.Errorf("words lost: %s", got)
	}
	if strings.Contains(got, "uploads/") {
		t.Errorf("a file address is shown as text: %s", got)
	}
}
