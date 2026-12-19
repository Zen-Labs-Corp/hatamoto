package wpimport

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

const elTplHeading = `{"id":"h1","elType":"widget","widgetType":"heading","settings":{"title":"Book a repair"},"elements":[]}`

func elTplPage(widget string) string {
	return `[{"id":"c1","elType":"container","settings":{"content_width":"full"},"elements":[` + widget + `]}]`
}

func elTplShortcode(id, code string) string {
	return `{"id":"` + id + `","elType":"widget","widgetType":"shortcode","settings":{"shortcode":"` + strings.ReplaceAll(code, `"`, `\"`) + `"},"elements":[]}`
}

func elTplItem(id, typ, status, title, data string) string {
	return `<item><title>` + title + `</title><link>https://old.example.test/` + id + `/</link><wp:post_id>` + id + `</wp:post_id><wp:post_name>p` + id + `</wp:post_name><wp:status>` + status + `</wp:status><wp:post_type>` + typ + `</wp:post_type><content:encoded><![CDATA[<p>x</p>]]></content:encoded>` +
		`<wp:postmeta><wp:meta_key>_elementor_edit_mode</wp:meta_key><wp:meta_value>builder</wp:meta_value></wp:postmeta>` +
		`<wp:postmeta><wp:meta_key>_elementor_data</wp:meta_key><wp:meta_value><![CDATA[` + data + `]]></wp:meta_value></wp:postmeta></item>`
}

func elTplExport(t *testing.T, items ...string) *Dump {
	t.Helper()
	d, err := ParseWXR(strings.NewReader(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/"><channel><title>Old</title><link>https://old.example.test</link><wp:wxr_version>1.2</wp:wxr_version><wp:base_site_url>https://old.example.test</wp:base_site_url>`+
		strings.Join(items, "")+`</channel></rss>`), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// elTplImport is page 1 of an export that also holds the library lib.
func elTplImport(t *testing.T, page string, lib map[string]string) (layoutResult, *Dump) {
	t.Helper()
	items := []string{elTplItem("1", "page", "publish", "One", page)}
	for _, id := range slices.Sorted(maps.Keys(lib)) {
		items = append(items, elTplItem(id, "elementor_library", "publish", "Part "+id, lib[id]))
	}
	d := elTplExport(t, items...)
	if len(d.Items) != 1 {
		t.Fatalf("%d items, want the page only", len(d.Items))
	}
	res, ok := buildLayout(&d.Items[0], nil, layoutEnv{})
	if !ok || res.Doc == nil {
		t.Fatalf("no layout: %s", res.Note)
	}
	return res, d
}

// A page shows a saved template through a shortcode, a Template widget or a
// global widget, and holds only the template's number.
func TestElementorTemplatesFillThePage(t *testing.T) {
	lib := map[string]string{
		"70": `[{"id":"t1","elType":"container","settings":{"content_width":"full"},"elements":[` + elTplHeading + `]}]`,
		"71": `[{"id":"g1","elType":"widget","widgetType":"button","settings":{"text":"Call the workshop","link":{"url":"/call/"}},"elements":[]}]`,
		"72": elTplPage(elTplShortcode("s9", `[elementor-template id="70"]`)),
		"73": elTplPage(elTplShortcode("s8", `[elementor-template id="73"]`) + `,` + elTplHeading),
	}
	for name, c := range map[string]struct{ widget, want, kind string }{
		"shortcode":          {elTplShortcode("s1", `[elementor-template id="70"]`), "Book a repair", "heading"},
		"shortcode, bare id": {elTplShortcode("s1", ` [elementor-template id=70] `), "Book a repair", "heading"},
		"template widget":    {`{"id":"w1","elType":"widget","widgetType":"template","settings":{"template_id":"70"},"elements":[]}`, "Book a repair", "heading"},
		"number as number":   {`{"id":"w1","elType":"widget","widgetType":"template","settings":{"template_id":70},"elements":[]}`, "Book a repair", "heading"},
		"global widget":      {`{"id":"71","elType":"widget","widgetType":"global","templateID":"71","settings":{"text":"Call the workshop"},"elements":[]}`, "Call the workshop", "button"},
		"template inside":    {elTplShortcode("s1", `[elementor-template id="72"]`), "Book a repair", "heading"},
		"template in itself": {elTplShortcode("s1", `[elementor-template id="73"]`), "Book a repair", "heading"},
	} {
		res, _ := elTplImport(t, elTplPage(c.widget), lib)
		if got := mustJSON(t, res.Doc.Nodes); !strings.Contains(got, c.want) || strings.Contains(got, "elementor-template") {
			t.Errorf("%s: got %.300s, want %q and no shortcode", name, got, c.want)
		}
		if len(elTestFind(res, c.kind)) == 0 {
			t.Errorf("%s: no %s in %v", name, c.kind, elTestKinds(res))
		}
	}
}

func TestElementorTemplateNotInTheFile(t *testing.T) {
	res, d := elTplImport(t, elTplPage(elTplShortcode("s1", `[elementor-template id="99"]`)+`,`+elTplHeading), nil)
	if got := mustJSON(t, res.Doc.Nodes); strings.Contains(got, "elementor-template") || !strings.Contains(got, "Book a repair") {
		t.Errorf("got %s, want the page without the shortcode", got)
	}
	if w := strings.Join(d.Warnings, "\n"); !strings.Contains(w, "1 saved Elementor template") {
		t.Errorf("warnings = %q, want the missing template named", w)
	}
}

// Templates that hold each other many times must not grow a page without end.
func TestElementorTemplatesStayBounded(t *testing.T) {
	lib := map[string]string{"16": elTplPage(elTplHeading)}
	for i, id := range []string{"10", "11", "12", "13", "14", "15"} {
		next := []string{"11", "12", "13", "14", "15", "16"}[i]
		lib[id] = elTplPage(strings.TrimSuffix(strings.Repeat(elTplShortcode("s", `[elementor-template id="`+next+`"]`)+",", 40), ","))
	}
	res, d := elTplImport(t, elTplPage(elTplShortcode("s1", `[elementor-template id="10"]`)+`,`+elTplHeading), lib)
	if n := len(d.Items[0].Meta[elementorDataKey]); n > maxElementorDataBytes {
		t.Fatalf("page grew to %d bytes", n)
	}
	if got := mustJSON(t, res.Doc.Nodes); !strings.Contains(got, "Book a repair") {
		t.Error("the page's own heading is gone")
	}
}

// A shortcode of a plugin prints nothing without it; a form shortcode shows
// the imported form.
func TestElementorShortcodeWidget(t *testing.T) {
	env := layoutEnv{formSlug: func(k string) (string, bool) { return "contact", k == formKey(PluginCF7, "12") }}
	res := elTestLayout(t, elTplPage(elTplShortcode("s1", `[photo-feed feed=1]`)+`,`+elTplShortcode("s2", `[contact-form-7 id="12" title="Contact"]`)+`,`+
		elTplShortcode("s3", `[box color="red"]Open on Sunday[/box]`)+`,`+elTplShortcode("s4", `Ring us [today]`)), env)
	got := elTestText(res)
	for _, bad := range []string{"photo-feed", "contact-form-7", "[box", "[/box"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q is shown as text: %q", bad, got)
		}
	}
	for _, want := range []string{"Open on Sunday", "Ring us [today]"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is gone: %q", want, got)
		}
	}
	if f := elTestFind(res, "form"); len(f) != 1 || f[0].P["slug"] != "contact" {
		t.Errorf("form = %+v", f)
	}
}

// Through the export file: the library is read, a form inside a template is
// imported once however many pages show it, and a draft template stays out.
func TestElementorTemplatesFromExport(t *testing.T) {
	form := `{"id":"f1","elType":"widget","widgetType":"form","settings":{"form_name":"Repairs","form_fields":[{"custom_id":"email","field_type":"email","field_label":"Email"}]},"elements":[]}`
	d := elTplExport(t,
		elTplItem("1", "page", "publish", "One", elTplPage(elTplShortcode("s1", `[elementor-template id="70"]`))),
		elTplItem("2", "page", "publish", "Two", elTplPage(elTplShortcode("s2", `[elementor-template id="70"]`)+`,`+elTplShortcode("s3", `[elementor-template id="80"]`))),
		elTplItem("70", "elementor_library", "publish", "Repairs", elTplPage(elTplHeading+`,`+form)),
		elTplItem("80", "elementor_library", "draft", "Old offer", elTplPage(elTplHeading)))
	if len(d.Items) != 2 {
		t.Fatalf("%d items, want the 2 pages", len(d.Items))
	}
	forms := elementorForms(d.Items)
	if len(forms) != 1 || forms[0].ID != "70-f1" {
		t.Fatalf("forms = %+v, want one, of the template", forms)
	}
	env := layoutEnv{formSlug: func(k string) (string, bool) { return "repairs", k == formKey(PluginElementor, "70-f1") }}
	for i := range d.Items {
		res, ok := buildLayout(&d.Items[i], nil, env)
		if !ok || !strings.Contains(elTestText(res), "Book a repair") || len(elTestFind(res, "form")) != 1 {
			t.Errorf("page %s: ok %v, kinds %v", d.Items[i].ID, ok, elTestKinds(res))
		}
	}
	if w := strings.Join(d.Warnings, "\n"); !strings.Contains(w, "1 saved Elementor template") {
		t.Errorf("warnings = %q, want the missing template named", w)
	}
}
