package admin

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

const (
	builderOnlyDoc  = `{"page_doc":{"v":2,"nodes":[{"id":"c1","t":"container","c":[{"id":"h1","t":"heading","p":{"text":"Hi","level":2}}]}]}}`
	builderMarker   = `data-hm-builder`
	classicMarker   = `data-hm-page-editor`
	brokenDocAttrs  = `{"page_doc":{"v":9,"nodes":"nope"},"page_sections":[{"id":"html_1","type":"html","content":{"html":"<p>x</p>"},"sort_order":0}]}`
	validDocSection = `{"page_doc":{"v":2,"nodes":[{"id":"s1","t":"component","p":{"type":"html","content":{"html":"<p>x</p>"}}}]}}`
)

func TestBuilderDocStates(t *testing.T) {
	t.Parallel()

	cases := []struct {
		attrs string
		want  docState
	}{
		{`{}`, docNone},
		{`{"page_sections":[]}`, docNone},
		{`{"page_doc":null}`, docNone},
		{builderOnlyDoc, docOK},
		{`{"page_doc":{"v":2,"nodes":[]}}`, docOK},
		{brokenDocAttrs, docBroken},
		{`{"page_doc":"x"}`, docBroken},
		{`{"page_sections":[{"id":"a"},{"id":"a"}]}`, docLegacy},
		{`{"page_sections":[{"id":"a"},{"id":"a"}],"page_doc":null}`, docLegacy},
		{`{"page_sections":[{"id":"a","type":"html","content":{}}]}`, docNone},
	}
	for _, c := range cases {
		if _, got := builderDoc(&entity.Entity{Attributes: jsontext.Value(c.attrs)}); got != c.want {
			t.Errorf("builderDoc(%s) = %d, want %d", c.attrs, got, c.want)
		}
	}
}

func TestEditorChoiceByPageDoc(t *testing.T) {
	t.Parallel()

	r := newEditorRig(t)
	get := func(attrs string) (int, string) {
		r.ent.Attributes = jsontext.Value(attrs)
		rec := r.do("GET", r.path(), "owner-token", nil, nil)
		return rec.Code, rec.Body.String()
	}

	for name, attrs := range map[string]string{"builder-only": builderOnlyDoc, "v1-expressible": validDocSection} {
		code, body := get(attrs)
		if code != http.StatusOK || !strings.Contains(body, builderMarker) || strings.Contains(body, classicMarker) {
			t.Errorf("%s doc: %d, builder=%v classic=%v", name, code, strings.Contains(body, builderMarker), strings.Contains(body, classicMarker))
		}
	}

	// No page_doc: the builder opens on the in-memory conversion.
	code, body := get(`{"page_sections":[{"id":"html_1","type":"html","content":{"html":"<p>x</p>"},"sort_order":0}]}`)
	if code != http.StatusOK || !strings.Contains(body, builderMarker) || strings.Contains(body, classicMarker) || !strings.Contains(body, "html_1") {
		t.Errorf("no page_doc: %d, want the builder on the converted sections", code)
	}

	// An unreadable page_doc: the recovery screen, never a form.
	code, body = get(brokenDocAttrs)
	if code != http.StatusUnprocessableEntity || strings.Contains(body, builderMarker) || strings.Contains(body, classicMarker) || !strings.Contains(body, "cannot be read") {
		t.Errorf("broken doc: %d, want the recovery screen", code)
	}
}

func TestBuilderBarSaveStateAndMenu(t *testing.T) {
	t.Parallel()

	r := newEditorRig(t)
	r.ent.Attributes = jsontext.Value(builderOnlyDoc)
	body := r.do("GET", r.path(), "owner-token", nil, nil).Body.String()
	has(t, body, `data-hm-bs-state`, `class="hm-savestate" data-state="saved"`, `<span class="hm-savestate__text">Saved</span>`,
		`popovertarget="bs-more"`, `data-hm-post="/admin/entities/`+r.ent.ID.String()+`/delete"`,
		`aria-label="Undo"`,
		`data-hm-bs-sitestyles`, `data-hm-bs-keys aria-haspopup="dialog" aria-keyshortcuts="?">Keyboard shortcuts</button>`,
		`data-hm-bs-zoomtrigger`, `id="bs-zoom"`, `class="hm-menu__item" role="menuitemradio" aria-checked="true" data-zoom="fit"`, `data-zoom="fit"`, `data-zoom="50"`, `data-zoom="75"`, `data-zoom="100"`, `data-hm-bs-preview`, `title="Publish to view"`, `data-hm-danger>Delete page</a>`, `data-hm-confirm="This page moves to Trash with its version history. You can restore it from Trash."`, `data-hm-confirm-label="Delete page"`, `aria-label="Navigator"`, `aria-label="Inspector"`, `data-hm-bs-toggle="nav"`, `data-hm-bs-toggle="insp"`,
		`data-flip=""`)
	lacks(t, body, "Update page", "data-hm-bs-device-item", `aria-label="Shortcuts"`, `data-hm-bs-proxy="[data-hm-bs-keys]"`)
	if n := strings.Count(body, "data-hm-bs-keys"); n != 1 {
		t.Errorf("data-hm-bs-keys appears %d times, want 1 (the More menu item)", n)
	}
	// Undo and Redo share one arrow icon: Undo alone is mirrored (css .hm-bs__tools [data-flip]), so the two differ.
	if n := strings.Count(body, "data-flip"); n != 1 {
		t.Errorf("data-flip appears %d times, want 1 (Undo)", n)
	}
}

// Preview links to the view URL on a published page; on a draft it is a save-and-preview button, or a disabled, explained one without a link store.
func TestBuilderBarPreview(t *testing.T) {
	t.Parallel()

	r := newEditorRig(t)
	r.a.deps.Content.PublicPath = func(_ context.Context, e *entity.Entity) string { return "/" + e.Slug }
	r.ent.Status = entity.StatusPublished
	r.ent.Attributes = jsontext.Value(builderOnlyDoc)
	body := r.do("GET", r.path(), "owner-token", nil, nil).Body.String()
	has(t, body, `href="/`+r.ent.Slug+`" aria-label="Preview" data-hm-bs-preview="" rel="noopener" target="_blank" title="Preview the live page"`, `data-hm-bs-proxy="[data-hm-bs-preview]">Preview</button>`)
	lacks(t, body, `title="Publish to view"`)

	r.ent.Status = entity.StatusDraft
	body = r.do("GET", r.path(), "owner-token", nil, nil).Body.String()
	has(t, body, `aria-label="Preview" aria-describedby="bs-preview-why" aria-disabled="true" data-hm-bs-preview="" title="Publish to view"`, `id="bs-preview-why">Publish to view</span>`)
	lacks(t, body, `rel="noopener" target="_blank"`, `data-hm-bs-proxy="[data-hm-bs-preview]"`, `disabled="disabled" title="Publish to view"`)

	// A draft or scheduled page the user can share: an enabled, JS-only button that saves and opens a link.
	r.a.deps.Content.PreviewLinks = &fakeLinks{}
	for _, st := range []entity.EntityStatus{entity.StatusDraft, entity.StatusScheduled} {
		r.ent.Status = st
		body = r.do("GET", r.path(), "owner-token", nil, nil).Body.String()
		has(t, body, `data-hm-bs-preview`, `title="Save and preview this draft in a new tab"`, `data-hm-bs-js`, `data-hm-bs-proxy="[data-hm-bs-preview]">Preview</button>`, `/builder/preview-link`)
		lacks(t, body, `Publish to view`, `aria-disabled="true" data-hm-bs-preview`, `"preview":"`)
	}

	// A published page with the render wired offers the unsaved-edits route to the screen.
	r.ent.Status = entity.StatusPublished
	r.a.deps.Content.Preview = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	body = r.do("GET", r.path(), "owner-token", nil, nil).Body.String()
	has(t, body, `/builder/preview"`)
	lacks(t, body, `preview-link`)
	r.a.deps.Content.Preview = nil
	r.a.deps.Content.PreviewLinks = nil

	// No Publish action (a reusable block) or no public address: Preview is absent, not a false promise.
	r.ent.Status = entity.StatusPublished
	r.a.deps.Content.PublicPath = func(context.Context, *entity.Entity) string { return "" }
	body = r.do("GET", r.path(), "owner-token", nil, nil).Body.String()
	lacks(t, body, `data-hm-bs-preview`, `Publish to view`)
}

// A published page says "Update" in the bar and in the no-JS outline: one label for one action.
// (The draft fixture shows neither, so this runs on a published entity.)
func TestBuilderUpdateLabelMatchesBarAndOutline(t *testing.T) {
	t.Parallel()

	r := newEditorRig(t)
	r.ent.Status = entity.StatusPublished
	r.ent.Attributes = jsontext.Value(builderOnlyDoc)
	body := r.do("GET", r.path(), "owner-token", nil, nil).Body.String()
	if n := strings.Count(body, "<span>Update</span>"); n != 2 {
		t.Errorf("%d Update buttons, want 2 (bar and outline)", n)
	}
	lacks(t, body, "Update page")
}

func TestPostForDocPageReachesBuilderHandler(t *testing.T) {
	t.Parallel()

	r := newEditorRig(t)
	r.ent.Attributes = jsontext.Value(builderOnlyDoc)
	rec := r.post(r.path(), url.Values{"version": {"1"}, "_op": {"save"}})
	if rec.Code != http.StatusFound && rec.Code != http.StatusSeeOther {
		t.Fatalf("doc page POST = %d, want the builder handler to save and redirect", rec.Code)
	}
	if rec.Header().Get("Location") != r.path() {
		t.Errorf("redirect to %q", rec.Header().Get("Location"))
	}

	// A page with only sections is saved by the same handler, on its conversion.
	r.ent.Attributes = jsontext.Value(`{"page_sections":[{"id":"a","type":"html","content":{"html":"<p>x</p>"},"sort_order":0}]}`)
	if rec := r.post(r.path(), url.Values{"version": {"1"}, "_op": {"save"}}); rec.Code != http.StatusFound && rec.Code != http.StatusSeeOther {
		t.Fatalf("sections-only page POST = %d, want the builder handler to save and redirect", rec.Code)
	}
}

func TestNewDraftAttributes(t *testing.T) {
	t.Parallel()

	r := newDraftRig(t)
	for typ, want := range map[string]string{"page": `{"page_doc":{"v":2,"nodes":[]}}`, "post": `{}`} {
		rec := r.do("POST", "/admin/entities/drafts", "owner-token", url.Values{"type": {typ}}, nil)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("%s draft: %d", typ, rec.Code)
		}
		var got jsontext.Value
		for _, e := range r.ents.ents {
			if strings.HasPrefix(e.Name, "Untitled "+typ) {
				got = e.Attributes
			}
		}
		if string(got) != want {
			t.Errorf("%s draft attributes = %s, want %s", typ, got, want)
		}
	}

	// The first save of the empty doc keeps the page_sections mirror empty.
	stored := jsontext.Value(`{"page_doc":{"v":2,"nodes":[]}}`)
	out, err := entity.NormalizeAttributes(stored, stored)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]jsontext.Value
	if err := jsonx.Unmarshal(out, &m, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	if s := strings.TrimSpace(string(m["page_sections"])); s != "" && s != "[]" && s != "null" {
		t.Errorf("page_sections mirror = %s, want empty or absent", s)
	}
}

// The boot JSON sits in a <script> element as template.HTML: jsonx.HTMLSafe's HTML
// escaping is what keeps a title or text from closing it.
func TestBuilderBootJSONCannotCloseItsScript(t *testing.T) {
	t.Parallel()

	const evil = `</script><script>alert(1)</script><!--`
	r := newEditorRig(t)
	doc, _ := jsonx.Marshal(map[string]any{"page_doc": map[string]any{"v": 2, "nodes": []any{
		map[string]any{"id": "c1", "t": "container", "c": []any{
			map[string]any{"id": "h1", "t": "heading", "p": map[string]any{"text": evil, "level": 2}},
		}},
	}}})
	r.ent.Attributes = doc
	r.ent.Name = evil
	rec := r.do("GET", r.path(), "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, builderMarker) {
		t.Fatalf("builder screen: %d", rec.Code)
	}
	const open = `id="hm-builder-boot">`
	i := strings.Index(body, open)
	if i < 0 {
		t.Fatal("no boot element")
	}
	rest := body[i+len(open):]
	end := strings.Index(rest, "</script>")
	if end < 0 {
		t.Fatal("boot element is not closed")
	}
	payload := rest[:end]
	if strings.ContainsAny(payload, "<>&") {
		t.Errorf("boot JSON carries raw HTML characters: %.200s", payload)
	}
	var got struct {
		Name string `json:"name"`
		Doc  struct {
			Nodes []struct {
				C []struct {
					P map[string]any `json:"p"`
				} `json:"c"`
			} `json:"nodes"`
		} `json:"doc"`
	}
	if err := jsonx.Unmarshal([]byte(payload), &got, jsonx.StoredLoose); err != nil {
		t.Fatalf("boot JSON: %v", err)
	}
	if got.Name != evil || got.Doc.Nodes[0].C[0].P["text"] != evil {
		t.Errorf("payload does not round-trip: %q / %v", got.Name, got.Doc.Nodes[0].C[0].P)
	}
	if strings.Contains(body, "<script>alert(1)") {
		t.Error("the page carries the injected script element")
	}
}

func TestBuilderBootOptionsListSchemasAndTerms(t *testing.T) {
	t.Parallel()

	r := newEditorRig(t)
	r.terms.add(601, "category", "News", "news", nil)
	r.terms.add(602, "tag", "Go", "go", nil)
	r.ent.Attributes = jsontext.Value(builderOnlyDoc)
	rec := r.do("GET", r.path(), "owner-token", nil, nil)
	body := rec.Body.String()
	const open = `id="hm-builder-boot">`
	i := strings.Index(body, open)
	if rec.Code != http.StatusOK || i < 0 {
		t.Fatalf("builder screen: %d", rec.Code)
	}
	rest := body[i+len(open):]
	var boot struct {
		Options map[string][]string `json:"options"`
	}
	if err := jsonx.Unmarshal([]byte(rest[:strings.Index(rest, "</script>")]), &boot, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string][]string{"terms": {"category:news", "tag:go"}, "schemas": {"service", "page", "recipe"}} {
		got := boot.Options[kind]
		for _, w := range want {
			if !slices.Contains(got, w) {
				t.Errorf("options[%s] = %v, missing %s", kind, got, w)
			}
		}
	}
	for _, slug := range boot.Options["schemas"] {
		if slug == "block" || slug == "theme_part" {
			t.Errorf("reuse schema %s offered to loops", slug)
		}
	}
	if boot.Options["forms"] == nil || boot.Options["menus"] == nil {
		t.Error("forms/menus options must stay present")
	}
}

// The boot carries the per-kind universal keys (u) and the published pages the link field offers.
func TestBuilderBootCarriesUniversalKeysAndPages(t *testing.T) {
	t.Parallel()

	r := newEditorRig(t)
	r.ents.addEntity(71, r.page, "Pricing", "pricing", entity.StatusPublished, `{"body":"x"}`, t0)
	r.ents.addEntity(73, r.recipe, "Newer recipe", "newer", entity.StatusPublished, `{}`, t0.Add(time.Hour))
	r.ents.addEntity(72, r.page, "Secret", "secret", entity.StatusDraft, `{"body":"x"}`, t0)
	r.a.deps.Content.PublicPath = func(_ context.Context, e *entity.Entity) string { return "/" + e.Slug }
	r.ent.Attributes = jsontext.Value(builderOnlyDoc)
	body := r.do("GET", r.path(), "owner-token", nil, nil).Body.String()
	const open = `id="hm-builder-boot">`
	i := strings.Index(body, open)
	if i < 0 {
		t.Fatal("no boot element")
	}
	rest := body[i+len(open):]
	var boot struct {
		Options map[string][]string `json:"options"`
		Kinds   []struct {
			Kind string   `json:"kind"`
			U    []string `json:"u"`
			IA   bool     `json:"ia"`
		} `json:"kinds"`
	}
	if err := jsonx.Unmarshal([]byte(rest[:strings.Index(rest, "</script>")]), &boot, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	got := boot.Options["pages"]
	if !slices.Contains(got, "/pricing") || !slices.Contains(got, "/newer") || slices.Contains(got, "/secret") {
		t.Errorf("options.pages = %v, want the published entities only", got)
	}
	if slices.Index(got, "/pricing") > slices.Index(got, "/newer") {
		t.Errorf("options.pages = %v: pages come before posts", got)
	}
	if r.ents.maxLimit > 100 {
		t.Errorf("the page list asked for %d a page; the repository serves 100 at most and falls back to 20 above it", r.ents.maxLimit)
	}
	u := map[string][]string{}
	ia := map[string]bool{}
	for _, k := range boot.Kinds {
		u[k.Kind] = k.U
		ia[k.Kind] = k.IA
	}
	if !ia["button"] || !ia["menu"] || !ia["form"] || ia["text"] || ia["container"] || ia["image"] {
		t.Errorf("interactive kinds in the boot: button %v menu %v form %v text %v container %v", ia["button"], ia["menu"], ia["form"], ia["text"], ia["container"])
	}
	if !slices.Contains(boot.Options["reserved"], "main-content") || !slices.Contains(boot.Options["reserved"], "toc") {
		t.Errorf("options.reserved = %v", boot.Options["reserved"])
	}
	if !slices.Contains(u["container"], "anchor") || !slices.Contains(u["button"], "aria") || !slices.Contains(u["button"], "tip") {
		t.Errorf("u = container %v, button %v", u["container"], u["button"])
	}
	if slices.Contains(u["component"], "anchor") || slices.Contains(u["spacer"], "anchor") {
		t.Errorf("component/spacer must not take anchor: %v %v", u["component"], u["spacer"])
	}
}

// A page whose page_sections cannot become a doc (duplicate or unusable ids)
// opens the recovery screen with the cause and the CLI hint, and every builder
// write route refuses it: nothing is stored.
func TestUnconvertibleLegacyPageIsRefused(t *testing.T) {
	t.Parallel()

	r := newBuilderRenderRig(t)
	const legacy = `{"page_sections":[{"id":"a","type":"html","content":{"html":"<p>x</p>"},"sort_order":0},{"id":"a","type":"html","content":{"html":"<p>y</p>"},"sort_order":1}]}`
	r.page.Attributes = jsontext.Value(legacy)
	version := r.page.Version

	code, body := func() (int, string) {
		rec := r.do("GET", r.url(r.page, "/edit"), "owner-token", nil, nil)
		return rec.Code, rec.Body.String()
	}()
	if code != http.StatusConflict || strings.Contains(body, builderMarker) ||
		!strings.Contains(body, "legacy layout") || !strings.Contains(body, "Entity "+r.page.ID.String()) || !strings.Contains(body, "page_doc through the API or MCP") || !strings.Contains(body, "section ids must be unique") {
		t.Errorf("GET: %d, want the legacy recovery screen:\n%s", code, body)
	}

	doc := `{"v":2,"nodes":[]}`
	for _, p := range []struct{ name, path, body string }{
		{"save", r.url(r.page, "/builder/save"), saveBody(version, doc, "save", "")},
		{"autosave", r.url(r.page, "/builder/save"), saveBody(version, doc, "autosave", "")},
		{"stage", r.url(r.page, "/builder/stage"), `{"doc":` + doc + `}`},
		{"component", r.url(r.page, "/builder/component"), `{"doc":` + doc + `}`},
		{"render", r.url(r.page, "/edit/render"), `{"doc":` + doc + `}`},
	} {
		if rec := r.postJSON(p.path, "owner-token", p.body, nil); rec.Code != http.StatusConflict {
			t.Errorf("%s: %d, want 409: %s", p.name, rec.Code, rec.Body)
		}
	}
	if rec := r.post(r.url(r.page, "/edit"), url.Values{"version": {"1"}, "_op": {"save"}}); rec.Code != http.StatusConflict {
		t.Errorf("outline POST: %d, want 409", rec.Code)
	}
	if rec := r.post(r.url(r.page, "/versions/1/nodes/x/restore"), url.Values{}); rec.Code != http.StatusConflict {
		t.Errorf("node restore: %d, want 409", rec.Code)
	}
	if string(r.page.Attributes) != legacy || r.page.Version != version {
		t.Errorf("a refused write stored something: v%d %s", r.page.Version, r.page.Attributes)
	}
}

// The link field's page list costs a fixed number of queries: one list per
// schema page and one batch resolve per list, never one per entity, and a
// schema without a public URL is not listed at all.
func TestBuilderPagesAreResolvedInBatches(t *testing.T) {
	t.Parallel()

	r := newEditorRig(t)
	for i := range 30 {
		slug := fmt.Sprintf("p%02d", i)
		r.ents.addEntity(100+i, r.page, slug, slug, entity.StatusPublished, `{"body":"x"}`, t0)
	}
	r.ents.addEntity(200, r.recipe, "Soup", "soup", entity.StatusPublished, `{}`, t0)
	var batches, singles int
	var asked []string
	c := &r.a.deps.Content
	c.PublicPath = func(_ context.Context, e *entity.Entity) string { singles++; return "/" + e.Slug }
	c.PublicPaths = func(_ context.Context, sc *entity.EntitySchema, rows []*entity.Entity) ([]string, bool) {
		if sc.Slug == r.recipe.Slug {
			return nil, false // no public URL
		}
		if len(rows) == 0 {
			return nil, true
		}
		batches++
		asked = append(asked, sc.Slug)
		out := make([]string, len(rows))
		for i, e := range rows {
			out[i] = "/" + e.Slug
		}
		return out, true
	}
	r.ent.Attributes = jsontext.Value(builderOnlyDoc)
	before := r.ents.lists
	got := r.a.builderPages(httptest.NewRequest("GET", "/", nil))
	if singles != 0 || batches != len(asked) || slices.Contains(asked, r.recipe.Slug) || !slices.Contains(asked, r.page.Slug) {
		t.Errorf("single lookups %d, batches %d for %v; want 0 and one batch per routed schema", singles, batches, asked)
	}
	if slices.Contains(got, "/soup") || !slices.Contains(got, "/p00") || !slices.Contains(got, "/p29") {
		t.Errorf("pages = %v", got)
	}
	if n := r.ents.lists - before; n > len(asked) {
		t.Errorf("%d entity list queries for 30 entities, want one per routed schema (%d)", n, len(asked))
	}
}

// Each boot section carries its schema's top-level fields, in Inspector form
// order, so the Navigator can list a section's content.
func TestBuilderBootSectionsCarryFields(t *testing.T) {
	t.Parallel()

	r := newEditorRig(t)
	r.ent.Attributes = jsontext.Value(builderOnlyDoc)
	rec := r.do("GET", r.path(), "owner-token", nil, nil)
	body := rec.Body.String()
	const open = `id="hm-builder-boot">`
	i := strings.Index(body, open)
	if rec.Code != http.StatusOK || i < 0 {
		t.Fatalf("builder screen: %d", rec.Code)
	}
	rest := body[i+len(open):]
	var got struct {
		Sections []struct {
			Type        string                              `json:"type"`
			Description string                              `json:"description"`
			Fields      []struct{ Key, Label, Kind string } `json:"fields"`
			Example     map[string]any                      `json:"example"`
		} `json:"sections"`
	}
	if err := jsonx.Unmarshal([]byte(rest[:strings.Index(rest, "</script>")]), &got, jsonx.StoredLoose); err != nil {
		t.Fatalf("boot JSON: %v", err)
	}
	type f struct{ Key, Label, Kind string }
	want := map[string][]f{
		"hero": {{"heading", "Heading", "text"}, {"image", "Image", "link"}, {"faqs", "Questions", "list"}},
		"html": {{"html", "HTML", "richtext"}},
	}
	for _, s := range got.Sections {
		var have []f
		for _, x := range s.Fields {
			have = append(have, f(x))
		}
		if !slices.Equal(have, want[s.Type]) {
			t.Errorf("section %s fields = %v, want %v", s.Type, have, want[s.Type])
		}
		switch s.Type {
		case "hero":
			if s.Description != "A big opening" {
				t.Errorf("hero description = %q", s.Description)
			}
			if s.Example["heading"] != "<b>A clear headline</b>" {
				t.Errorf("hero example = %v", s.Example)
			}
		case "html":
			if s.Example != nil || s.Description != "" {
				t.Errorf("html carries description/example: %q %v", s.Description, s.Example)
			}
		}
		delete(want, s.Type)
	}
	if len(want) != 0 {
		t.Errorf("sections missing from boot: %v", want)
	}
}

// The Pages tab lists drafts too, marks the page being edited, skips archived
// entities and adds the current page when the walk misses it; options.pages
// stays the published paths only.
func TestBuilderPageList(t *testing.T) {
	t.Parallel()

	r := newEditorRig(t)
	r.ents.addEntity(71, r.page, "Pricing", "pricing", entity.StatusPublished, `{"body":"x"}`, t0)
	r.ents.addEntity(72, r.page, "Secret", "secret", entity.StatusDraft, `{"body":"x"}`, t0)
	r.ents.addEntity(73, r.page, "Old", "old", entity.StatusArchived, `{"body":"x"}`, t0)
	r.ents.addEntity(74, r.service, "Not a page", "not-a-page", entity.StatusPublished, `{"summary":"x"}`, t0) // the builder does not edit this type
	// like production: the would-be address, whatever the status
	r.a.deps.Content.PublicPath = func(_ context.Context, e *entity.Entity) string { return "/" + e.Slug }
	post := r.ents.addSchema(20, "Post", "post", `{"type":"object","properties":{"content":{"type":"string"}}}`, `{}`, true)
	for i := range 150 {
		r.ents.addEntity(1000+i, post, "Post", fmt.Sprintf("post-%d", i), entity.StatusPublished, `{"content":"x"}`, t0)
	}
	req := httptest.NewRequest("GET", "/", nil)
	r.ents.mu.Lock()
	r.ents.lists = 0
	r.ents.mu.Unlock()
	byTitle := map[string]bootPage{}
	for _, p := range r.a.builderPageList(req, r.ent) {
		byTitle[p.Title] = p
	}
	r.ents.mu.Lock()
	lists := r.ents.lists
	r.ents.mu.Unlock()
	if lists > 3 { // the page and service types, one list each; the 150 posts must cost none (2 pages of 100)
		t.Errorf("%d list calls: the post type was listed", lists)
	}
	if _, ok := byTitle["Old"]; ok || len(byTitle) < 3 {
		t.Fatalf("page list = %+v, want Landing, Pricing and Secret but not the archived Old", byTitle)
	}
	if _, ok := byTitle["Not a page"]; ok {
		t.Errorf("page list = %+v, want only the entities the builder edits", byTitle)
	}
	if p := byTitle["Landing"]; !p.Current || p.Status != "draft" || p.EditHref != "/admin/entities/"+r.ent.ID.String()+"/edit" {
		t.Errorf("current page = %+v", p)
	}
	if p := byTitle["Secret"]; p.Current || p.Path != "" || p.Status != "draft" {
		t.Errorf("draft page = %+v", p)
	}
	if p := byTitle["Pricing"]; p.Current || p.Path != "/pricing" {
		t.Errorf("published page = %+v", p)
	}
	// a page the schemas do not route is still listed as the current one
	other := &entity.Entity{ID: r.ent.ID, Name: "Elsewhere", Status: entity.StatusDraft}
	r.a.deps.Content.PublicPath = nil
	got := r.a.builderPageList(req, other)
	if len(got) != 1 || !got[0].Current || got[0].Title != "Elsewhere" {
		t.Errorf("unrouted current page = %+v", got)
	}
	if pubs := r.a.builderPages(req); len(pubs) != 0 {
		t.Errorf("options.pages = %v with no path service", pubs)
	}
}

// The boot lists each items source with the params it declares, and a loop's
// stored params survive a save.
func TestBuilderBootLoopSourcesAndParamsPersist(t *testing.T) {
	registerParamSources(t)
	r := newEditorRig(t)
	r.ent.Attributes = jsontext.Value(builderOnlyDoc)
	body := r.do("GET", r.path(), "owner-token", nil, nil).Body.String()
	const open = `id="hm-builder-boot">`
	i := strings.Index(body, open)
	if i < 0 {
		t.Fatal("no boot element")
	}
	rest := body[i+len(open):]
	var boot struct {
		LoopSources []bootLoopSource    `json:"loopSources"`
		Options     map[string][]string `json:"options"`
	}
	if err := jsonx.Unmarshal([]byte(rest[:strings.Index(rest, "</script>")]), &boot, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	if len(boot.LoopSources) != 2 {
		t.Fatalf("loopSources = %+v, want the two items sources", boot.LoopSources)
	}
	plain, filtered := boot.LoopSources[0], boot.LoopSources[1]
	if plain.ID != "ext.cal.all" || plain.Label != "All" || len(plain.Params) != 0 {
		t.Errorf("plain source = %+v", plain)
	}
	if filtered.ID != "ext.cal.events" || len(filtered.Params) != 2 || filtered.Params[0].Type != "select" ||
		len(filtered.Params[0].Options) != 2 || filtered.Params[0].Options[0].Label != "Workshops" || filtered.Params[0].Options[1].Label != "talk" {
		t.Errorf("filtered source = %+v", filtered)
	}
	if got := boot.Options["sources"]; !slices.Equal(got, []string{"ext.cal.all", "ext.cal.events"}) {
		t.Errorf("options.sources = %v, must stay the id list", got)
	}

	s := newSaveRig(t)
	doc := `{"v":2,"nodes":[{"id":"l1","t":"loop","p":{"from":"source","source":"ext.cal.events","limit":3,"params":{"cat":"ws","days":30,"upcoming":true}},"c":[{"id":"h1","t":"heading","p":{"text":"x","level":2}}]}]}`
	if code, out := s.save(t, s.page, saveBody(1, doc, "save", "")); code != 200 || !out.OK {
		t.Fatalf("save: %d %+v", code, out)
	}
	stored, _ := storedDoc(t, s.ents.ents[s.page.ID])
	if !strings.Contains(string(stored), `"params":{"cat":"ws","days":30,"upcoming":true}`) {
		t.Errorf("stored doc lost the loop params: %s", stored)
	}
}

func registerParamSources(t *testing.T) {
	t.Helper()
	builder.SetExtSources([]builder.ExtSource{
		{Plugin: "cal", Name: "all", Label: "All", Kind: builder.ExtItems},
		{Plugin: "cal", Name: "events", Label: "Events", Kind: builder.ExtItems, Params: []builder.ExtParam{
			{Name: "cat", Label: "Category", Type: "select", Options: []builder.ExtOption{{Value: "ws", Label: "Workshops"}, {Value: "talk"}}},
			{Name: "days", Label: "Days ahead", Type: "number"},
		}},
	})
	t.Cleanup(func() { builder.SetExtSources(nil) })
}

func TestSectionExampleDroppedWhenNotEncodable(t *testing.T) {
	t.Parallel()

	ok := sectionExample(jsontext.Value(`{"x-hm-section":{"example":{"headline":"a"}}}`))
	if string(ok) != `{"headline":"a"}` {
		t.Fatalf("valid example = %s", ok)
	}
	dup := sectionExample(jsontext.Value(`{"x-hm-section":{"example":{"headline":"a","headline":"b"}}}`))
	if dup != nil {
		t.Fatalf("duplicate-name example = %s, want nil", dup)
	}
}
