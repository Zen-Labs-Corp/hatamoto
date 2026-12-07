//go:build integration

package wpimport

import (
	"os"
	"strings"
	"testing"
	"time"
)

func diviWXR(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/divi/divi.wxr.xml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// pageDoc is the stored page_doc of an imported item, nil when it has none.
func (e *acfEnv) pageDoc(wpID string) map[string]any {
	e.t.Helper()
	doc, _ := e.attrs(wpID)["page_doc"].(map[string]any)
	return doc
}

// diviKinds counts the node kinds of a stored doc.
func diviKinds(nodes []any, into map[string]int) map[string]int {
	for _, n := range nodes {
		m, _ := n.(map[string]any)
		kind, _ := m["t"].(string)
		into[kind]++
		kids, _ := m["c"].([]any)
		diviKinds(kids, into)
	}
	return into
}

func dropDiviForms(e *acfEnv) {
	_, _ = e.db.Pool().Exec(e.ctx, `DELETE FROM hatamoto_forms WHERE slug IN ('contact', 'contact-2')`)
}

func TestImportDiviWXR_Integration(t *testing.T) {
	e := newACFEnv(t, diviWXR(t))
	dropDiviForms(e)
	t.Cleanup(func() { dropDiviForms(e) })
	res := e.run().res

	// About: a section holding two columns, with the module kinds mapped.
	doc := e.pageDoc("10")
	if doc == nil {
		t.Fatal("page 10 has no page_doc")
	}
	nodes, _ := doc["nodes"].([]any)
	if first, _ := nodes[0].(map[string]any); first["t"] != "container" {
		t.Fatalf("first node = %v", first)
	}
	kinds := diviKinds(nodes, map[string]int{})
	if kinds["columns"] < 1 || kinds["heading"] < 1 || kinds["richtext"] < 1 || kinds["image"] < 1 || kinds["button"] < 1 {
		t.Errorf("kinds = %v", kinds)
	}
	if strings.Contains(e.text(`SELECT attributes::text FROM hatamoto_entities WHERE metadata->>'import_key' = $1`, KeyPrefix(e.srv.URL)+"10"), "et_pb_") {
		t.Error("page 10 keeps a Divi shortcode")
	}

	// Contact: one form, placed in the doc and in the body.
	forms := e.importedForms()
	if len(forms) != 1 {
		t.Fatalf("forms = %d, want 1", len(forms))
	}
	var slug string
	for s := range forms {
		slug = s
	}
	contact := e.pageDoc("11")
	if contact == nil || !strings.Contains(e.text(`SELECT (attributes->'page_doc')::text FROM hatamoto_entities WHERE metadata->>'import_key' = $1`, KeyPrefix(e.srv.URL)+"11"), `"slug": "`+slug+`"`) {
		t.Errorf("page 11 doc has no form node for %q: %v", slug, contact)
	}
	if diviKinds(contact["nodes"].([]any), map[string]int{})["form"] != 1 {
		t.Errorf("page 11 kinds = %v", diviKinds(contact["nodes"].([]any), map[string]int{}))
	}
	if body := e.body("11"); !strings.Contains(body, `[form slug="`+slug+`"]`) {
		t.Errorf("page 11 body lacks the form shortcode: %q", body)
	}

	// Team: the unknown module keeps its text and is reported by name.
	if team := e.text(`SELECT (attributes->'page_doc')::text FROM hatamoto_entities WHERE metadata->>'import_key' = $1`, KeyPrefix(e.srv.URL)+"12"); !strings.Contains(team, "Ada Example") {
		t.Errorf("page 12 doc lacks the module text: %s", team)
	}
	report := reportText(res)
	for _, want := range []string{"/team", "et_pb_team_member (text kept)"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}

	// The post has no builder: clean HTML, no page_doc.
	post := e.attrs("20")
	if _, ok := post["page_doc"]; ok {
		t.Error("the post has a page_doc")
	}
	pb := e.body("20")
	if strings.Contains(pb, "[et_pb_") || !strings.Contains(pb, "Post text kept") {
		t.Errorf("post body = %q", pb)
	}
	if res.Failed != 0 {
		t.Errorf("failed = %d", res.Failed)
	}
}

func TestImportDiviReimport_Integration(t *testing.T) {
	e := newACFEnv(t, diviWXR(t))
	dropDiviForms(e)
	t.Cleanup(func() { dropDiviForms(e) })
	e.run()
	forms := e.count(`SELECT count(*) FROM hatamoto_forms`)
	key := KeyPrefix(e.srv.URL)

	// An earlier text-only import: page 10 has no page_doc and is not edited.
	// Removing the doc touches updated_at, so the importer's stamp follows it.
	e.text(`WITH u AS (UPDATE hatamoto_entities SET attributes = attributes - 'page_doc' WHERE metadata->>'import_key' = $1 RETURNING 1) SELECT count(*)::text FROM u`, key+"10")
	if e.pageDoc("10") != nil {
		t.Fatal("page_doc not removed")
	}
	var updated time.Time
	if err := e.db.Pool().QueryRow(e.ctx, `SELECT updated_at FROM hatamoto_entities WHERE metadata->>'import_key' = $1`, key+"10").Scan(&updated); err != nil {
		t.Fatal(err)
	}
	e.text(`WITH u AS (UPDATE hatamoto_import_map SET hash = $1 WHERE source = $2 AND kind = $3 AND source_id = '10' RETURNING 1) SELECT count(*)::text FROM u`, stamp(updated), e.store.Ref(), KindEntity)
	// Run 2 upgrades it and creates no second form.
	r2 := e.run()
	if e.pageDoc("10") == nil {
		t.Error("run 2 did not give page 10 its page_doc")
	}
	if got := e.count(`SELECT count(*) FROM hatamoto_forms`); got != forms {
		t.Errorf("forms %d -> %d", forms, got)
	}
	if len(r2.res.KeptEdits) != 0 {
		t.Errorf("kept edits = %v", r2.res.KeptEdits)
	}

	// The page loses its Divi layout in WordPress: the layout of run 2 must not outlive it.
	for i := range e.dump.Items {
		if e.dump.Items[i].ID == "10" {
			e.dump.Items[i].Content, e.dump.Items[i].Raw = "<p>Rebuilt without Divi</p>", "<p>Rebuilt without Divi</p>"
		}
	}
	e.run()
	if got := e.text(`SELECT (attributes->'page_doc')::text FROM hatamoto_entities WHERE metadata->>'import_key' = $1`, key+"10"); strings.Contains(got, "Our services") || !strings.Contains(got, "Rebuilt without Divi") {
		t.Errorf("page 10 still shows the old layout: %s", got)
	}

	// An edit in Hatamoto: run 3 leaves page 12 as it is.
	before := e.attrs("12")
	e.text(`WITH u AS (UPDATE hatamoto_entities SET updated_at = now() + interval '1 minute' WHERE metadata->>'import_key' = $1 RETURNING 1) SELECT count(*)::text FROM u`, key+"12")
	r3 := e.run()
	if !strings.Contains(strings.Join(r3.res.KeptEdits, "|"), "(12)") {
		t.Errorf("kept edits = %v", r3.res.KeptEdits)
	}
	if after := e.attrs("12"); mustJSON(t, after) != mustJSON(t, before) {
		t.Errorf("page 12 changed:\n%v\n%v", before, after)
	}
	if got := reportText(r3.res); !strings.Contains(got, "edited in Hatamoto, layout not applied") {
		t.Errorf("run 3 report:\n%s", got)
	}
}

// TestImportDiviOffSiteMedia_Integration: a layout image is imported only from
// a wp-content tree, like a body image; any other URL is left alone, not fetched.
func TestImportDiviOffSiteMedia_Integration(t *testing.T) {
	e := newACFEnv(t, diviWXR(t))
	dropDiviForms(e)
	t.Cleanup(func() { dropDiviForms(e) })
	base := e.srv.URL
	e.dump.Items = append(e.dump.Items, Item{
		ID: "40", Type: "page", Status: "publish", Slug: "offsite", Title: "Off site", Link: base + "/offsite/",
		Content: `[et_pb_section background_image="` + base + `/tracker/bg.gif"][et_pb_row][et_pb_column type="4_4"]` +
			`[et_pb_image src="` + base + `/tracker/pixel.gif" alt="t"][/et_pb_image]` +
			`[et_pb_image src="` + base + `/wp-content/uploads/ok.jpg" alt="ok"][/et_pb_image]` +
			`[/et_pb_column][/et_pb_row][/et_pb_section]`,
	})
	e.dump.Items[len(e.dump.Items)-1].Raw = e.dump.Items[len(e.dump.Items)-1].Content
	e.run()
	doc := e.text(`SELECT (attributes->'page_doc')::text FROM hatamoto_entities WHERE metadata->>'import_key' = $1`, KeyPrefix(base)+"40")
	if !strings.Contains(doc, base+"/tracker/pixel.gif") {
		t.Errorf("the off-site image was fetched or dropped: %s", doc)
	}
	if strings.Contains(doc, "bg.gif") {
		t.Errorf("the off-site background was kept: %s", doc)
	}
	if n := strings.Count(doc, "/media/"); n != 1 {
		t.Errorf("%d media URLs in the doc, want 1 (the wp-content image): %s", n, doc)
	}
}
