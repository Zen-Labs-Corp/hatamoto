package wpimport

import (
	"strings"
	"testing"
)

// Elementor prints titles as HTML, so its data often holds "&amp;" in them.
// A builder text is escaped when it is shown: kept as stored, the visitor
// reads "Oil &amp; Gas".
func TestElementorTitlesWithEntities(t *testing.T) {
	w := func(id, typ, set string) string {
		return `{"id":"` + id + `","elType":"widget","widgetType":"` + typ + `","settings":` + set + `,"elements":[]}`
	}
	res := elTestLayout(t, `[{"id":"k1","elType":"container","settings":{"content_width":"full"},"elements":[`+strings.Join([]string{
		w("a1", "heading", `{"title":"Oil &amp; Gas"}`),
		w("a2", "heading", `{"title":"Parts &lt;5kg &amp; <em>tools</em>"}`),
		w("a3", "button", `{"text":"Terms &amp; prices","link":{"url":"/terms/"}}`),
		w("a4", "icon-list", `{"icon_list":[{"text":"Licensed &amp; insured"}]}`),
		w("a5", "icon-box", `{"title_text":"Fast &amp; fair","description_text":"x"}`),
		w("a6", "accordion", `{"tabs":[{"tab_title":"Delivery &amp; pickup","tab_content":"<p>Yes &amp; yes</p>"}]}`),
		w("a7", "tabs", `{"tabs":[{"tab_title":"Hours &#038; days","tab_content":"<p>x</p>"}]}`),
		w("a8", "counter", `{"ending_number":5,"title":"Shops &amp; depots"}`),
		w("a9", "testimonial", `{"testimonial_content":"Good &amp; quick","testimonial_name":"Sam &amp; Jo"}`),
	}, ",")+`]}]`, layoutEnv{})
	got := strings.NewReplacer(`\u0026`, "&", `\u003c`, "<", `\u003e`, ">").Replace(mustJSON(t, res.Doc.Nodes))
	for _, want := range []string{`"text":"Oil & Gas"`, `"html":"Parts &lt;5kg &amp; <em>tools</em>"`, `"text":"Terms & prices"`, `"items":"Licensed & insured"`, `"text":"Fast & fair"`,
		`"title":"Delivery & pickup"`, `"html":"<p>Yes &amp; yes</p>"`, `"label":"Hours & days"`, `"label":"Shops & depots"`, `"text":"Good & quick"`, `"cite":"Sam & Jo"`} {
		if !strings.Contains(got, want) {
			t.Errorf("want %s in %s", want, got)
		}
	}
}
