//go:build integration

package wpimport

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/jsonx"
)

func elementorFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/elementor/" + name)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture's JSON escapes slashes; newACFEnv swaps the plain host name.
	return strings.ReplaceAll(string(b), `https:\/\/old.example.test`, "https://old.example.test")
}

// pageDoc parses the stored page_doc of attrs; ok is false when there is none.
func pageDoc(t *testing.T, attrs map[string]any) (*builder.Doc, bool) {
	t.Helper()
	raw, ok := attrs["page_doc"]
	if !ok {
		return nil, false
	}
	b, err := jsonx.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	d, err := builder.Parse(b)
	if err != nil {
		t.Fatalf("stored page_doc does not parse: %v", err)
	}
	return d, true
}

// docKinds is every node kind of the doc.
func docKinds(d *builder.Doc) map[string]bool {
	kinds := map[string]bool{}
	var walk func(ns []*builder.Node)
	walk = func(ns []*builder.Node) {
		for _, n := range ns {
			kinds[n.T] = true
			walk(n.C)
		}
	}
	walk(d.Nodes)
	return kinds
}

// docText is the props of the whole doc as one string.
func docText(t *testing.T, d *builder.Doc) string {
	t.Helper()
	b, err := jsonx.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var mediaPathRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`/media/[0-9a-f-]+/[0-9a-f]+\.jpg`) })

// mediaBlind is the doc as JSON with the stored media file names blanked: a
// re-import downloads the inline images again.
func mediaBlind(t *testing.T, doc any) string {
	t.Helper()
	b, err := jsonx.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return mediaPathRe().ReplaceAllString(string(b), "/media/-")
}

func bodyOf(attrs map[string]any) string {
	s, _ := attrs["content"].(string)
	return s
}

func builderPage(res *Result, id string) *BuilderPage {
	if res.Builders == nil {
		return nil
	}
	for i := range res.Builders.Pages {
		if res.Builders.Pages[i].ID == id {
			return &res.Builders.Pages[i]
		}
	}
	return nil
}

func TestImportElementorWXR_Integration(t *testing.T) {
	e := newACFEnv(t, elementorFixture(t, "elementor.wxr.xml"))
	res := e.run().res

	// A1: classic and container pages get a page_doc; the body stays (Q1).
	a101 := e.attrs("101")
	d101, ok := pageDoc(t, a101)
	if !ok {
		t.Fatalf("page 101 has no page_doc: %v", a101)
	}
	kinds := docKinds(d101)
	for _, k := range []string{"container", "columns", "heading", "richtext", "image", "button", "accordion", "tabs", "list", "stat", "quote", "form"} {
		if !kinds[k] {
			t.Errorf("page 101 doc has no %q node (kinds %v)", k, kinds)
		}
	}
	if d101.Nodes[0].T != "container" || d101.Nodes[0].P["tag"] != "section" {
		t.Errorf("page 101 first node = %s %v, want container tag section", d101.Nodes[0].T, d101.Nodes[0].P)
	}
	d102, ok := pageDoc(t, e.attrs("102"))
	if !ok {
		t.Fatal("page 102 has no page_doc")
	}
	for _, k := range []string{"container", "heading", "richtext", "button", "gallery", "video", "divider", "spacer"} {
		if !docKinds(d102)[k] {
			t.Errorf("page 102 doc has no %q node", k)
		}
	}
	if !strings.Contains(docText(t, d101), "quietly reliable websites") {
		t.Error("page 101 doc lost the text-editor words")
	}

	// A5: a post has no builder, so clean HTML only with all its words.
	a201 := e.attrs("201")
	if _, ok := a201["page_doc"]; ok {
		t.Error("post 201 got a page_doc")
	}
	body := bodyOf(a201)
	if strings.Contains(body, "elementor") {
		t.Errorf("post 201 body still has Elementor markup: %q", body)
	}
	for _, w := range []string{"Harvest news", "Apples ripened early along the orchard lane."} {
		if !strings.Contains(body, w) {
			t.Errorf("post 201 body lost %q: %q", w, body)
		}
	}

	// A3: Pro widgets keep their text in the doc and are listed.
	text := docText(t, d101)
	for _, w := range []string{"Spring open studio", "Walk in any Saturday morning", "See dates"} {
		if !strings.Contains(text, w) {
			t.Errorf("page_doc lost %q", w)
		}
	}
	p := builderPage(res, "101")
	if p == nil {
		t.Fatalf("no builder page 101 in %+v", res.Builders)
	}
	if !p.Layout || p.Route != RouteJSON {
		t.Errorf("page 101 = %+v, want layout via json", p)
	}
	for _, n := range []string{"posts loop", "slider"} {
		if !containsString(p.Dropped, n) {
			t.Errorf("page 101 dropped %v, want %q", p.Dropped, n)
		}
	}

	// A4: the form is imported and referenced by slug.
	if res.Forms == nil {
		t.Fatal("no forms result")
	}
	var f *FormResult
	for i := range res.Forms.Forms {
		if res.Forms.Forms[i].Plugin == PluginElementor {
			f = &res.Forms.Forms[i]
		}
	}
	if f == nil || f.Slug == "" {
		t.Fatalf("no imported elementor form in %+v", res.Forms.Forms)
	}
	if !strings.Contains(text, `"slug":"`+f.Slug+`"`) {
		t.Errorf("page_doc has no form node with slug %q", f.Slug)
	}
	if containsString(p.Dropped, "form") {
		t.Errorf("imported form listed as dropped: %v", p.Dropped)
	}

	rep := reportText(res)
	for _, w := range []string{"Elementor", "mapped", "dropped"} {
		if !strings.Contains(rep, w) {
			t.Errorf("report lacks %q:\n%s", w, rep)
		}
	}
}

func containsString(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// The REST route has no _elementor_data: the Dump is built here with the
// rendered page as Item.Content and run through the same steps as a WXR.
func TestImportElementorREST_Integration(t *testing.T) {
	e := newACFEnv(t, plainBlogWXR)
	e.dump = &Dump{Site: e.dump.Site, Items: []Item{{
		ID: "301", Type: "page", Status: "publish", Slug: "rest-services", Title: "Rest services",
		Content: strings.ReplaceAll(elementorFixture(t, "page-rest-sections.html"), "https://old.example.test", e.srv.URL),
		Link:    e.srv.URL + "/rest-services/",
	}}}
	res := e.run().res

	attrs := e.attrs("301")
	doc, ok := pageDoc(t, attrs)
	if !ok {
		t.Fatalf("REST page has no page_doc: %v", attrs)
	}
	p := builderPage(res, "301")
	if p == nil || p.Route != RouteHTML || !p.Layout {
		t.Fatalf("builder page = %+v, want layout via html", p)
	}
	rep := reportText(res)
	for _, w := range []string{"Elementor*", "rebuilt from the finished page"} {
		if !strings.Contains(rep, w) {
			t.Errorf("report lacks %q:\n%s", w, rep)
		}
	}
	text := docText(t, doc) + bodyOf(attrs)
	for _, w := range []string{"Full name", "Your message", "Kiln notes from spring"} {
		if !strings.Contains(text, w) {
			t.Errorf("text %q lost", w)
		}
	}
	if !containsString(p.Dropped, "form") {
		t.Errorf("dropped = %v, want form", p.Dropped)
	}
}

func TestImportElementorReimport_Integration(t *testing.T) {
	e := newACFEnv(t, elementorFixture(t, "elementor.wxr.xml"))
	e.run()
	first := e.attrs("101")["page_doc"]
	if first == nil {
		t.Fatal("no page_doc after the first run")
	}

	// A key a later layout does not have must not survive a re-import.
	id := e.entityID("101")
	if _, err := e.db.Pool().Exec(e.ctx, `UPDATE hatamoto_entities SET attributes = jsonb_set(attributes, '{page_doc,stale}', '"x"') WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Pool().Exec(e.ctx, `UPDATE hatamoto_import_map m SET hash = to_char(e.updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"') FROM hatamoto_entities e WHERE e.id = m.target_id AND m.target_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	e.run()
	second := e.attrs("101")["page_doc"]
	if m, _ := second.(map[string]any); m["stale"] != nil {
		t.Errorf("stale key survived the re-import: %v", m["stale"])
	}
	if a, b := mediaBlind(t, first), mediaBlind(t, second); a != b {
		t.Errorf("page_doc changed between identical runs:\n%s\n%s", a, b)
	}

	// An edit in Hatamoto: the layout is left alone.
	if _, err := e.db.Pool().Exec(e.ctx, `UPDATE hatamoto_entities SET attributes = jsonb_set(attributes, '{page_doc,edited}', '"y"'), updated_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	edited := e.attrs("101")["page_doc"]
	res := e.run().res
	if got := e.attrs("101")["page_doc"]; !reflect.DeepEqual(edited, got) {
		t.Errorf("edited page_doc was rewritten:\n%v\n%v", edited, got)
	}
	if !strings.Contains(reportText(res), "left alone") {
		t.Errorf("report has no left-alone note:\n%s", reportText(res))
	}
	// The page shows its builder layout as edited, so it is reported as kept, not as overwritten.
	if !strings.Contains(strings.Join(res.KeptEdits, "|"), "(101)") || strings.Contains(strings.Join(res.OverwrittenEdits, "|"), "(101)") {
		t.Errorf("edited page 101: kept %v, overwritten %v", res.KeptEdits, res.OverwrittenEdits)
	}
}

// A page imported as a body, then saved in the builder, shows its builder
// layout in place of the body. A re-sync wrote the WordPress body under that
// layout: nothing visible changed, yet the page was reported as overwritten
// with the WordPress version. It is now kept whole and listed as kept.
func TestImportReimportKeepsBuilderEditedPage_Integration(t *testing.T) {
	e := newACFEnv(t, plainBlogWXR)
	e.run()
	id := e.entityID("3")
	const rebuilt = `{"v":2,"nodes":[{"id":"t","t":"text","p":{"text":"Rebuilt in the builder"}}]}`
	if _, err := e.db.Pool().Exec(e.ctx, `UPDATE hatamoto_entities SET attributes = jsonb_set(attributes, '{page_doc}', $2::jsonb), updated_at = now() + interval '1 minute' WHERE id = $1`, id, rebuilt); err != nil {
		t.Fatal(err)
	}
	before := e.attrs("3")
	for i := range e.dump.Items {
		if e.dump.Items[i].ID == "3" {
			e.dump.Items[i].Content, e.dump.Items[i].Raw = "<p>Changed in WordPress</p>", "<p>Changed in WordPress</p>"
		}
	}
	res := e.run().res
	if !strings.Contains(strings.Join(res.KeptEdits, "|"), "(3)") || strings.Contains(strings.Join(res.OverwrittenEdits, "|"), "(3)") {
		t.Errorf("builder-edited page 3: kept %v, overwritten %v", res.KeptEdits, res.OverwrittenEdits)
	}
	if after := e.attrs("3"); mustJSON(t, after) != mustJSON(t, before) {
		t.Errorf("the builder-edited page changed:\n%v\n%v", before, after)
	}

	// A page edited without the builder (no layout) is still overwritten, as the option says.
	post := e.entityID("1")
	if _, err := e.db.Pool().Exec(e.ctx, `UPDATE hatamoto_entities SET updated_at = now() + interval '1 minute' WHERE id = $1`, post); err != nil {
		t.Fatal(err)
	}
	res = e.run().res
	if !strings.Contains(strings.Join(res.OverwrittenEdits, "|"), "(1)") {
		t.Errorf("post 1 edited without the builder: overwritten %v, kept %v", res.OverwrittenEdits, res.KeptEdits)
	}
}
