package admin

import (
	"encoding/json/jsontext"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// importedBody is the body of a page the WordPress import made from a block
// editor page: rich text in attributes.content, no builder layout.
const importedBody = `<p class="wp-block-paragraph">Every repair starts with a free check.</p><figure class="wp-block-image aligncenter"><img src="/media/a.jpg" alt="A bike on the stand"/></figure>`

// openedDoc opens e in the builder and returns the doc the screen starts from.
func openedDoc(t *testing.T, r *saveRig, e *entity.Entity) map[string]any {
	t.Helper()
	rec := r.do("GET", "/admin/entities/"+e.ID.String()+"/edit", "owner-token", nil, nil)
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
	var boot struct {
		Doc map[string]any `json:"doc"`
	}
	if err := jsonx.Unmarshal([]byte(rest[:strings.Index(rest, "</script>")]), &boot, jsonx.StoredLoose); err != nil {
		t.Fatalf("boot JSON: %v", err)
	}
	return boot.Doc
}

// An imported page opens in the builder on its text, under its title, and the
// first save keeps that text on the page next to what the owner added. Before,
// the builder opened an empty page and the save replaced the text with the new
// block alone, so the public page lost it.
func TestBuilderKeepsAnImportedPageBody(t *testing.T) {
	t.Parallel()

	r := newSaveRig(t)
	attrs, _ := jsonx.Marshal(map[string]any{"content": importedBody, "meta_description": "Bike repairs"})
	page := r.ents.addEntity(80, r.renderRig.page, "Services", "services", entity.StatusPublished, string(attrs), t0)

	doc := openedDoc(t, r, page)
	opened, _ := jsonx.Marshal(doc)
	for _, want := range []string{"Every repair starts with a free check.", `A bike on the stand`, `"type":"content"`, `<h1>Services</h1>`, `hm-entry`} {
		if !strings.Contains(string(opened), want) {
			t.Errorf("the builder opens without %q: %s", want, opened)
		}
	}

	// The owner adds a text block and selects Update.
	nodes, _ := doc["nodes"].([]any)
	doc["nodes"] = append(nodes, map[string]any{"id": "added", "t": "text", "p": map[string]any{"text": "Open on Saturdays"}})
	posted, _ := jsonx.Marshal(doc)
	if code, out := r.save(t, page, saveBody(1, string(posted), "save", "")); code != http.StatusOK || !out.OK {
		t.Fatalf("save: %d %+v", code, out)
	}
	var stored map[string]jsontext.Value
	if err := jsonx.Unmarshal(r.ents.ents[page.ID].Attributes, &stored); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Every repair starts with a free check.", "Open on Saturdays"} {
		if !strings.Contains(string(stored["page_doc"]), want) {
			t.Errorf("stored page_doc lacks %q: %s", want, stored["page_doc"])
		}
	}
	if _, ok := stored["content"]; ok {
		t.Errorf("the body was taken into the doc but a stale copy stays in content")
	}
	if string(stored["meta_description"]) != `"Bike repairs"` {
		t.Errorf("other attributes changed: %s", r.ents.ents[page.ID].Attributes)
	}
}

// The home page shows its body without the page title, so its doc has no
// title heading either.
func TestBuilderImportedHomePageHasNoTitleHeading(t *testing.T) {
	t.Parallel()

	r := newSaveRig(t)
	attrs, _ := jsonx.Marshal(map[string]any{"content": importedBody})
	home := r.ents.addEntity(81, r.renderRig.page, "Home", "home", entity.StatusPublished, string(attrs), t0)
	opened, _ := jsonx.Marshal(openedDoc(t, r, home))
	if !strings.Contains(string(opened), "Every repair starts with a free check.") || strings.Contains(string(opened), "<h1>") {
		t.Errorf("home page doc: %s", opened)
	}
}

// Only the page type: another type shows its body next to its doc on the
// public page, so its body stays where it is.
func TestBuilderLeavesOtherTypesBodies(t *testing.T) {
	t.Parallel()

	r := newSaveRig(t)
	other := r.ents.addSchema(9, "Landing", "landing", `{"type":"object","properties":{"page_sections":{"type":"array"},"content":{"type":"string"}}}`, `{}`, true)
	attrs, _ := jsonx.Marshal(map[string]any{"content": importedBody})
	e := r.ents.addEntity(82, other, "Spring", "spring", entity.StatusDraft, string(attrs), t0)
	opened, _ := jsonx.Marshal(openedDoc(t, r, e))
	if strings.Contains(string(opened), "free check") {
		t.Errorf("a non-page body was moved into the doc: %s", opened)
	}
	if string(r.ents.ents[e.ID].Attributes) != string(attrs) {
		t.Errorf("opening the builder wrote the page: %s", r.ents.ents[e.ID].Attributes)
	}
}
