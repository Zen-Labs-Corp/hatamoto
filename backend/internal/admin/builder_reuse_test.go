package admin

import (
	"encoding/json/jsontext"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

const (
	blockSchema = `{"type":"object","properties":{"description":{"type":"string"}}}`
	partSchema  = `{"type":"object","required":["slot"],"properties":{"slot":{"type":"string","enum":["header","footer","single","archive"]}}}`
	blockDoc    = `{"v":2,"nodes":[{"id":"b1","t":"heading","p":{"text":"Block","level":2}}]}`
)

// reuseRig is a save rig with the block and theme_part types and one block.
type reuseRig struct {
	*saveRig
	blockSc, partSc *entity.EntitySchema
	block           *entity.Entity
}

func newReuseRig(t *testing.T) *reuseRig {
	r := &reuseRig{saveRig: newSaveRig(t)}
	r.blockSc = r.ents.addSchema(8, "Block", "block", blockSchema, `{}`, true)
	r.partSc = r.ents.addSchema(9, "Theme part", "theme_part", partSchema, `{}`, true)
	r.block = r.ents.addEntity(80, r.blockSc, "Footer CTA", "footer-cta", entity.StatusDraft, `{"page_doc":`+blockDoc+`}`, t0)
	return r
}

func (r *reuseRig) part(n int, slot, doc string) *entity.Entity {
	return r.ents.addEntity(n, r.partSc, "Part "+slot, "part-"+slot, entity.StatusDraft, `{"slot":"`+slot+`","page_doc":`+doc+`}`, t0)
}

func (r *reuseRig) getJSON(t *testing.T, token, path string, into any) int {
	t.Helper()
	rec := r.do("GET", path, token, nil, nil)
	if into != nil && rec.Body.Len() > 0 {
		if err := jsonx.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatalf("%s: %v: %q", path, err, rec.Body)
		}
	}
	return rec.Code
}

func refDoc(id string) string {
	return `{"v":2,"nodes":[{"id":"r1","t":"ref","p":{"block":"` + id + `"}}]}`
}

func TestDraftRouteCreatesBlocksAndParts(t *testing.T) {
	t.Parallel()

	r := newReuseRig(t)
	rec := r.do("POST", "/admin/entities/drafts", "owner-token", url.Values{"type": {"block"}}, nil)
	if rec.Code != http.StatusSeeOther && rec.Code != http.StatusFound {
		t.Fatalf("block draft: %d %s", rec.Code, rec.Body)
	}
	for _, slot := range []string{"header", "footer", "single", "archive"} {
		rec := r.do("POST", "/admin/entities/drafts", "editor-token", url.Values{"type": {"theme_part"}, "slot": {slot}}, nil)
		if rec.Code != http.StatusSeeOther && rec.Code != http.StatusFound {
			t.Fatalf("%s part draft: %d %s", slot, rec.Code, rec.Body)
		}
	}
	var single, header *entity.Entity
	for _, e := range r.ents.ents {
		switch e.Name {
		case "Untitled single part":
			single = e
		case "Untitled header part":
			header = e
		}
	}
	if single == nil || header == nil {
		t.Fatal("part drafts not created")
	}
	if !strings.Contains(string(single.Attributes), `"t":"slot"`) || strings.Contains(string(header.Attributes), `"t":"slot"`) {
		t.Errorf("slot seeding: single %s header %s", single.Attributes, header.Attributes)
	}
	// A second click opens the same untouched draft.
	n := len(r.ents.ents)
	r.do("POST", "/admin/entities/drafts", "owner-token", url.Values{"type": {"block"}}, nil)
	r.do("POST", "/admin/entities/drafts", "editor-token", url.Values{"type": {"theme_part"}, "slot": {"header"}}, nil)
	if len(r.ents.ents) != n {
		t.Errorf("untouched drafts piled up: %d -> %d", n, len(r.ents.ents))
	}
	// A part needs a real slot; a block-type slug owned by a site type is refused.
	if rec := r.do("POST", "/admin/entities/drafts", "owner-token", url.Values{"type": {"theme_part"}, "slot": {"nope"}}, nil); rec.Code != 400 {
		t.Errorf("bad slot: %d", rec.Code)
	}
	r.blockSc.IsBuiltin = false
	if rec := r.do("POST", "/admin/entities/drafts", "owner-token", url.Values{"type": {"block"}}, nil); rec.Code != 400 {
		t.Errorf("site-owned block type: %d", rec.Code)
	}
}

func TestBlockAndPartOpenTheBuilderWithoutPublish(t *testing.T) {
	t.Parallel()

	r := newReuseRig(t)
	body := r.get(t, "owner-token", r.url(r.block, "/edit"), "")
	has(t, body, `data-hm-builder`, "Save component", `data-hm-bs-usage`, "No page uses this component yet", `aria-label="Component name"`, "Editing component")
	lacks(t, body, ">Publish<", "Update page", "Delete page", "This entity", "Delete entity", "data-hm-bs-preview", "Publish to view")
	has(t, body, `data-hm-confirm="This component moves to Trash with its version history. You can restore it from Trash."`, `data-hm-confirm-label="Delete component"`, `data-hm-danger>Delete component</a>`)
	if i := strings.Index(body, `"reuse":`); i < 0 || !strings.Contains(body[i:], `"role":"block"`) {
		t.Errorf("boot reuse missing: %.300s", body)
	}
	part := r.part(81, "header", `{"v":2,"nodes":[]}`)
	body = r.get(t, "owner-token", r.url(part, "/edit"), "")
	has(t, body, "Save part", `"role":"part"`, `"slot":"header"`, `data-hm-confirm-label="Delete part"`, `data-hm-danger>Delete part</a>`)
	lacks(t, body, ">Publish<", "data-hm-bs-usage", "Delete page", "This entity", "Delete entity")
}

func TestBlockShellListsUsage(t *testing.T) {
	t.Parallel()

	r := newReuseRig(t)
	r.page.Attributes = jsontext.Value(`{"page_doc":` + refDoc(r.block.ID.String()) + `}`)
	body := r.get(t, "owner-token", r.url(r.block, "/edit"), "")
	has(t, body, "Used on 1 page", `<a href="/admin/entities/`+r.page.ID.String()+`/edit">Builder only</a>`, "Missing component")
}

func TestBlockAndPartSaveRules(t *testing.T) {
	t.Parallel()

	r := newReuseRig(t)
	for _, op := range []string{"autosave", "publish"} {
		code, out := r.save(t, r.block, saveBody(1, blockDoc, op, ""))
		if code != 409 || out.Code != "not_savable_op" {
			t.Errorf("block %s: %d %+v", op, code, out)
		}
	}
	if code, out := r.save(t, r.block, saveBody(1, `{"v":2,"nodes":[{"id":"b1","t":"heading","p":{"text":"New","level":2}}]}`, "save", "")); code != 200 || !out.OK || out.Status != "draft" {
		t.Fatalf("block save: %d %+v", code, out)
	}

	slot := `{"v":2,"nodes":[{"id":"s1","t":"slot"}]}`
	two := `{"v":2,"nodes":[{"id":"s1","t":"slot"},{"id":"s2","t":"slot"}]}`
	empty := `{"v":2,"nodes":[]}`
	for _, tc := range []struct {
		slot, doc string
		code      int
	}{
		{"header", slot, 422}, {"header", empty, 200}, {"single", empty, 422}, {"single", two, 422}, {"single", slot, 200}, {"archive", slot, 200},
	} {
		p := r.part(82, tc.slot, `{"v":2,"nodes":[]}`)
		code, out := r.save(t, p, saveBody(1, tc.doc, "save", ""))
		if code != tc.code || (tc.code == 422 && out.Code != "part_slot") {
			t.Errorf("%s part %s: %d %+v", tc.slot, tc.doc, code, out)
		}
		delete(r.ents.ents, p.ID)
	}
	// replace is only for archive parts.
	repl := `{"v":2,"nodes":[{"id":"s1","t":"slot","p":{"replace":true}}]}`
	for _, tc := range []struct {
		slot string
		code int
	}{{"archive", 200}, {"single", 422}} {
		p := r.part(83, tc.slot, `{"v":2,"nodes":[]}`)
		code, out := r.save(t, p, saveBody(1, repl, "save", ""))
		if code != tc.code || (tc.code == 422 && out.Code != "part_slot") {
			t.Errorf("%s part with replace: %d %+v", tc.slot, code, out)
		}
		delete(r.ents.ents, p.ID)
	}
	// A page may not hold a slot.
	if code, out := r.save(t, r.page, saveBody(1, slot, "save", "")); code != 422 || out.Code != "part_slot" {
		t.Errorf("page with slot: %d %+v", code, out)
	}
}

func TestBlockSaveRefusesCycles(t *testing.T) {
	t.Parallel()

	r := newReuseRig(t)
	other := r.ents.addEntity(83, r.blockSc, "Other", "other", entity.StatusDraft, `{"page_doc":`+refDoc(r.block.ID.String())+`}`, t0)
	// block -> other -> block
	code, out := r.save(t, r.block, saveBody(1, refDoc(other.ID.String()), "save", ""))
	if code != 422 || out.Code != "ref_cycle" || !strings.Contains(out.Error, r.block.ID.String()) || !strings.Contains(out.Error, other.ID.String()) {
		t.Fatalf("cycle: %d %+v", code, out)
	}
	// Itself.
	if code, out := r.save(t, r.block, saveBody(1, refDoc(r.block.ID.String()), "save", "")); code != 422 || out.Code != "ref_cycle" {
		t.Errorf("self: %d %+v", code, out)
	}
	// A page may reference a block; a missing block is fine.
	if code, out := r.save(t, r.page, saveBody(1, refDoc(r.block.ID.String()), "save", "")); code != 200 {
		t.Errorf("page ref: %d %+v", code, out)
	}
	if code, _ := r.save(t, r.page, saveBody(2, refDoc("00000000-0000-0000-0000-00000000dead"), "save", "")); code != 200 {
		t.Errorf("missing block ref refused: %d", code)
	}
}

func TestMakeBlock(t *testing.T) {
	t.Parallel()

	r := newReuseRig(t)
	doc := `{"v":2,"nodes":[{"id":"c1","t":"container","c":[{"id":"h1","t":"heading","p":{"text":"Hi","level":2}}]},{"id":"c2","t":"container"}]}`
	post := func(token, body string) (int, map[string]any) {
		rec := r.postJSON(r.url(r.page, "/builder/block"), token, body, nil)
		var m map[string]any
		_ = jsonx.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m
	}
	before := string(r.page.Attributes)
	code, m := post("owner-token", `{"name":"Hero","nodeId":"c1","doc":`+doc+`}`)
	if code != 201 || m["id"] == "" || m["name"] != "Hero" || len(m["props"].([]any)) != 0 {
		t.Fatalf("make: %d %v", code, m)
	}
	var made *entity.Entity
	for _, e := range r.ents.ents {
		if e.Name == "Hero" {
			made = e
		}
	}
	if made == nil || made.SchemaID != r.blockSc.ID || made.Status != entity.StatusDraft {
		t.Fatalf("created: %+v", made)
	}
	stored := string(made.Attributes)
	if !strings.Contains(stored, `"Hi"`) || strings.Contains(stored, `"c1"`) || strings.Contains(stored, `"h1"`) || strings.Contains(stored, `"c2"`) {
		t.Errorf("block doc is not a fresh copy of the subtree: %s", stored)
	}
	if string(r.ents.ents[r.page.ID].Attributes) != before {
		t.Error("the page was changed")
	}
	if code, m := post("editor-token", `{"name":"Whole","doc":`+doc+`}`); code != 201 {
		t.Errorf("whole page as editor: %d %v", code, m)
	}
	for name, body := range map[string]string{
		"no name":      `{"name":" ","nodeId":"c1","doc":` + doc + `}`,
		"unknown node": `{"name":"X","nodeId":"zz","doc":` + doc + `}`,
		"slot":         `{"name":"X","doc":{"v":2,"nodes":[{"id":"s","t":"slot"}]}}`,
		"empty":        `{"name":"X","doc":{"v":2,"nodes":[]}}`,
		"bad doc":      `{"name":"X","doc":{"v":2,"nodes":[{"id":"a","t":"nope"}]}}`,
	} {
		if code, m := post("owner-token", body); code != 422 {
			t.Errorf("%s: %d %v", name, code, m)
		}
	}
	if rec := r.postJSON(r.url(r.page, "/builder/block"), "owner-token", `{"name":"x"}`, map[string]string{"X-CSRF-Token": ""}); rec.Code != 403 {
		t.Errorf("csrf: %d", rec.Code)
	}
	if rec := r.postJSON(r.url(r.page, "/builder/block"), "", `{"name":"x"}`, nil); rec.Code == 201 {
		t.Error("anonymous created a block")
	}
}

func TestBlockListNodesAndUsage(t *testing.T) {
	t.Parallel()

	r := newReuseRig(t)
	r.ents.addEntity(84, r.blockSc, "Alpha", "alpha-b", entity.StatusDraft, `{"page_doc":{"v":2,"nodes":[]}}`, t0)
	var list []blockItem
	if code := r.getJSON(t, "editor-token", "/admin/builder/blocks", &list); code != 200 || len(list) != 2 || list[0].Name != "Alpha" {
		t.Fatalf("list: %d %+v", code, list)
	}
	if code := r.getJSON(t, "owner-token", "/admin/builder/blocks?q=footer", &list); code != 200 || len(list) != 1 || list[0].Name != "Footer CTA" {
		t.Fatalf("search: %d %+v", code, list)
	}

	var a, b struct {
		Name  string `json:"name"`
		Nodes []struct {
			ID string `json:"id"`
		} `json:"nodes"`
	}
	path := "/admin/builder/blocks/" + r.block.ID.String()
	if code := r.getJSON(t, "owner-token", path, &a); code != 200 || a.Name != "Footer CTA" || len(a.Nodes) != 1 || a.Nodes[0].ID == "b1" {
		t.Fatalf("nodes: %d %+v", code, a)
	}
	r.getJSON(t, "owner-token", path, &b)
	if a.Nodes[0].ID == b.Nodes[0].ID {
		t.Error("ids repeat between fetches")
	}
	if code := r.getJSON(t, "owner-token", "/admin/builder/blocks/"+r.page.ID.String(), nil); code != 404 {
		t.Errorf("a page is not a block: %d", code)
	}
	if code := r.getJSON(t, "owner-token", "/admin/builder/blocks/nope/usage", nil); code != 404 {
		t.Errorf("bad id: %d", code)
	}

	r.page.Attributes = jsontext.Value(`{"page_doc":` + refDoc(r.block.ID.String()) + `}`)
	r.ents.addEntity(85, r.ents.schemaOf(fid(2)), "Text only", "text-only", entity.StatusDraft, `{"body":"`+r.block.ID.String()+`"}`, t0)
	var use struct {
		Users  []usageItem `json:"users"`
		Capped bool        `json:"capped"`
	}
	if code := r.getJSON(t, "owner-token", path+"/usage", &use); code != 200 || len(use.Users) != 1 || use.Users[0].ID != r.page.ID.String() ||
		use.Users[0].Href != "/admin/entities/"+r.page.ID.String()+"/edit" || use.Capped {
		t.Fatalf("usage: %d %+v", code, use)
	}
}

const makePropsDoc = `{"v":2,"nodes":[{"id":"c1","t":"container","c":[
{"id":"h1","t":"heading","p":{"text":"Basic","level":2},"b":{"text":"prop.outer"}},
{"id":"bt","t":"button","p":{"text":"Go","href":"/basic"}},
{"id":"bg","t":"text","p":{"text":"NEW","hidden":true}}]}]}`

func makeProps(r *reuseRig, props string) (int, map[string]any) {
	rec := r.postJSON(r.url(r.page, "/builder/block"), "owner-token",
		`{"name":"Plan","nodeId":"c1","doc":`+makePropsDoc+`,"props":`+props+`}`, nil)
	var m map[string]any
	_ = jsonx.Unmarshal(rec.Body.Bytes(), &m)
	return rec.Code, m
}

func TestMakeBlockWithProps(t *testing.T) {
	t.Parallel()

	r := newReuseRig(t)
	code, m := makeProps(r, `[
{"key":"title","type":"text","label":"Title","node":"h1","field":"text"},
{"key":"link","type":"link","label":"Link","node":"bt","field":"href"},
{"key":"featured","type":"toggle","label":"Featured","node":"bg","field":"hidden"}]`)
	if code != 201 {
		t.Fatalf("make: %d %v", code, m)
	}
	items, _ := m["props"].([]any)
	if len(items) != 3 {
		t.Fatalf("reply props: %v", m["props"])
	}
	want := map[string]any{"title": "Basic", "link": "/basic", "featured": false}
	for _, it := range items {
		o := it.(map[string]any)
		if o["default"] != want[o["key"].(string)] {
			t.Errorf("default of %v: %v", o["key"], o["default"])
		}
	}
	var made *entity.Entity
	for _, e := range r.ents.ents {
		if e.Name == "Plan" {
			made = e
		}
	}
	if made == nil {
		t.Fatal("block not created")
	}
	var attrs struct {
		Doc builder.Doc `json:"page_doc"`
	}
	if err := jsonx.Unmarshal(made.Attributes, &attrs); err != nil {
		t.Fatal(err)
	}
	if len(attrs.Doc.Props) != 3 {
		t.Fatalf("stored defs: %+v", attrs.Doc.Props)
	}
	kids := attrs.Doc.Nodes[0].C
	if kids[0].ID == "h1" || kids[0].B["text"] != "prop.title" || kids[1].B["href"] != "prop.link" || kids[2].B["hidden"] != "prop.featured" {
		t.Errorf("bindings or ids: %+v %+v %+v", kids[0], kids[1], kids[2])
	}
	if _, outer := kids[0].B["prop.outer"]; outer || len(kids[0].B) != 1 {
		t.Errorf("the outer binding survived: %v", kids[0].B)
	}
	if _, state := builderDoc(made); state != docOK {
		t.Error("stored block doc is not readable by the builder")
	}
}

func TestMakeBlockWithPropsRefused(t *testing.T) {
	t.Parallel()

	r := newReuseRig(t)
	for name, c := range map[string]struct{ body, code string }{
		"unknown node":   {`[{"key":"t","type":"text","label":"T","node":"zz","field":"text"}]`, "unknown_node"},
		"toggle on text": {`[{"key":"t","type":"toggle","label":"T","node":"h1","field":"text"}]`, "invalid_page_doc"},
		"duplicate key":  {`[{"key":"t","type":"text","label":"T","node":"h1","field":"text"},{"key":"t","type":"link","label":"U","node":"bt","field":"href"}]`, "invalid_page_doc"},
		"text on a href": {`[{"key":"t","type":"image","label":"T","node":"bt","field":"href"}]`, "invalid_page_doc"},
	} {
		code, m := makeProps(r, c.body)
		if code != 422 || m["code"] != c.code {
			t.Errorf("%s: %d %v", name, code, m)
		}
	}
}

const propBlockDoc = `{"v":2,"props":[
{"key":"title","type":"text","label":"Title"},
{"key":"featured","type":"toggle","label":"Featured"}],
"nodes":[{"id":"c1","t":"container","c":[
{"id":"h1","t":"heading","p":{"text":"Basic","level":2},"b":{"text":"prop.title"}},
{"id":"bg","t":"text","p":{"text":"NEW"},"b":{"hidden":"prop.featured"}}]}]}`

func TestBlockDetachAppliesProps(t *testing.T) {
	t.Parallel()

	r := newReuseRig(t)
	pb := r.ents.addEntity(86, r.blockSc, "Plan", "plan-b", entity.StatusDraft, `{"page_doc":`+propBlockDoc+`}`, t0)
	path := "/admin/builder/blocks/" + pb.ID.String() + "/detach"
	type reply struct {
		Nodes []*builder.Node `json:"nodes"`
	}
	detach := func(body string) (int, reply) {
		rec := r.postJSON(path, "owner-token", body, nil)
		var out reply
		_ = jsonx.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	var noBinds func(ns []*builder.Node)
	noBinds = func(ns []*builder.Node) {
		t.Helper()
		for _, n := range ns {
			if len(n.B) != 0 {
				t.Errorf("node %s keeps bindings %v", n.ID, n.B)
			}
			noBinds(n.C)
		}
	}

	code, a := detach(`{"props":{"title":"Team","featured":false}}`)
	if code != 200 || len(a.Nodes) != 1 || len(a.Nodes[0].C) != 2 {
		t.Fatalf("detach: %d %+v", code, a)
	}
	h, bg := a.Nodes[0].C[0], a.Nodes[0].C[1]
	if h.P["text"] != "Team" || bg.P["hidden"] != true || a.Nodes[0].ID == "c1" || h.ID == "h1" {
		t.Errorf("overrides or ids: %+v %+v", h, bg)
	}
	noBinds(a.Nodes)
	if _, again := detach(`{"props":{"title":"Team"}}`); again.Nodes[0].ID == a.Nodes[0].ID {
		t.Error("ids repeat between calls")
	}

	code, lit := detach(`{}`)
	if code != 200 || lit.Nodes[0].C[0].P["text"] != "Basic" || lit.Nodes[0].C[1].P["hidden"] != nil {
		t.Errorf("without props the literals stay: %d %+v", code, lit)
	}
	noBinds(lit.Nodes)

	if rec := r.postJSON("/admin/builder/blocks/"+r.page.ID.String()+"/detach", "owner-token", `{}`, nil); rec.Code != 404 {
		t.Errorf("a page is not a block: %d", rec.Code)
	}
	if rec := r.postJSON(path, "owner-token", `{"props":3}`, nil); rec.Code != 400 {
		t.Errorf("bad body: %d", rec.Code)
	}
}

func TestBlockNodesLeaveNoPropBinding(t *testing.T) {
	t.Parallel()

	r := newReuseRig(t)
	pb := r.ents.addEntity(86, r.blockSc, "Plan", "plan-b", entity.StatusDraft, `{"page_doc":`+propBlockDoc+`}`, t0)
	var got struct {
		Nodes []*builder.Node `json:"nodes"`
	}
	if code := r.getJSON(t, "owner-token", "/admin/builder/blocks/"+pb.ID.String(), &got); code != 200 {
		t.Fatalf("nodes: %d", code)
	}
	h := got.Nodes[0].C[0]
	if len(h.B) != 0 || h.P["text"] != "Basic" {
		t.Errorf("heading: b=%v p=%v, want no binding and the master literal", h.B, h.P)
	}
	if bg := got.Nodes[0].C[1]; len(bg.B) != 0 {
		t.Errorf("toggle node keeps binding %v", bg.B)
	}
}

func TestBlockNodesAndListCarryProps(t *testing.T) {
	t.Parallel()

	r := newReuseRig(t)
	pb := r.ents.addEntity(86, r.blockSc, "Plan", "plan-b", entity.StatusDraft, `{"page_doc":`+propBlockDoc+`}`, t0)

	var one struct {
		Props []struct {
			Key     string `json:"key"`
			Default any    `json:"default"`
		} `json:"props"`
	}
	if code := r.getJSON(t, "owner-token", "/admin/builder/blocks/"+pb.ID.String(), &one); code != 200 ||
		len(one.Props) != 2 || one.Props[0].Default != "Basic" || one.Props[1].Default != true {
		t.Fatalf("nodes props: %d %+v", code, one)
	}

	var list []struct {
		Name  string            `json:"name"`
		Props []builder.PropDef `json:"props"`
	}
	if code := r.getJSON(t, "owner-token", "/admin/builder/blocks", &list); code != 200 || len(list) != 2 {
		t.Fatalf("list: %d %+v", code, list)
	}
	for _, it := range list {
		switch {
		case it.Name == "Plan" && len(it.Props) != 2:
			t.Errorf("block with props lists %v", it.Props)
		case it.Name == "Footer CTA" && it.Props != nil:
			t.Errorf("block without props lists %v", it.Props)
		}
	}
}
