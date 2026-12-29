package admin

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

const episodeSchema = `{"type":"object","properties":{
	"content":{"type":"string"},"excerpt":{"type":"string"},
	"audio_url":{"type":"string"},"number":{"type":"integer"},
	"guests":{"type":"array","x-entity-schema":"guest","items":{"type":"string"}}}}`

// newEpisodeRig is the blog rig plus an editor:post type with fields of its own.
func newEpisodeRig(t *testing.T) (*blogRig, *entity.Entity) {
	t.Helper()
	r := newBlogRig(t)
	sch := r.ents.addSchema(21, "Episode", "episode", episodeSchema, `{"editor":"post"}`, false)
	ep := r.ents.addEntity(81, sch, "Pilot", "pilot", entity.StatusDraft, `{"content":"Body","audio_url":"https://example.test/a.mp3","number":3}`, t0)
	return r, ep
}

func TestBlogEditorShowsTheTypesOwnFields(t *testing.T) {
	t.Parallel()

	r, ep := newEpisodeRig(t)
	body := r.get(t, "owner-token", "/admin/entities/"+ep.ID.String()+"/edit", "")
	for _, want := range []string{`id="be-fields"`, "Episode details", `name="attr.audio_url"`, `name="attr.number"`, `data-hm-entityref`, `value="https://example.test/a.mp3"`} {
		if !strings.Contains(body, want) {
			t.Errorf("episode editor lacks %q", want)
		}
	}
	if strings.Contains(body, `name="attr.content"`) || strings.Contains(body, `name="attr.excerpt"`) {
		t.Error("the editor's own fields must not repeat in the details card")
	}
	if plain := r.get(t, "owner-token", r.path(), ""); strings.Contains(plain, "be-fields") {
		t.Error("the built-in post has no details card")
	}
}

func TestBlogEditorSavesTheTypesOwnFields(t *testing.T) {
	t.Parallel()

	r, ep := newEpisodeRig(t)
	path := "/admin/entities/" + ep.ID.String() + "/edit"
	stored := func() map[string]any {
		e, _ := r.ents.GetEntity(t.Context(), ep.ID)
		return attrsMap(e.Attributes)
	}
	rec := r.post(path, url.Values{"name": {"Pilot"}, "version": {"1"}, "_op": {"save"}, "_present.attr.number": {"1"}, "attr.audio_url": {"https://example.test/b.mp3"}, "attr.number": {"7"}})
	if rec.Code != 303 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if got := stored(); got["audio_url"] != "https://example.test/b.mp3" || got["number"] != float64(7) {
		t.Errorf("fields not stored: %v", got)
	}
	// A save that sends none of them keeps them.
	e, _ := r.ents.GetEntity(t.Context(), ep.ID)
	rec = r.post(path, url.Values{"name": {"Pilot 2"}, "version": {strconv.Itoa(e.Version)}, "_op": {"save"}})
	if rec.Code != 303 {
		t.Fatalf("title-only save: %d %s", rec.Code, rec.Body.String())
	}
	if got := stored(); got["audio_url"] != "https://example.test/b.mp3" || got["number"] != float64(7) {
		t.Errorf("an unsent field changed: %v", got)
	}
}

func TestBlogEditorRejectsABadTypeField(t *testing.T) {
	t.Parallel()

	r, ep := newEpisodeRig(t)
	rec := r.post("/admin/entities/"+ep.ID.String()+"/edit", url.Values{"name": {"Pilot"}, "version": {"1"}, "_op": {"save"}, "attr.number": {"x"}})
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "Enter a whole number") || !strings.Contains(rec.Body.String(), `id="be-fields"`) {
		t.Fatalf("bad number: %d %s", rec.Code, rec.Body.String())
	}
	e, _ := r.ents.GetEntity(t.Context(), ep.ID)
	if attrsMap(e.Attributes)["number"] != float64(3) {
		t.Errorf("a rejected save stored %v", attrsMap(e.Attributes))
	}
}

func TestDetailsTitleIsSingular(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]string{"Episode": "Episode details", "Episodes": "Episode details", "Press": "Press details", "Guide ": "Guide details"} {
		if got := detailsTitle(&entity.EntitySchema{Name: name}); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func TestBlogEditorRepeaterButtonsDoNotSave(t *testing.T) {
	t.Parallel()

	r := newBlogRig(t)
	sch := r.ents.addSchema(22, "Faq page", "faqpage", `{"type":"object","properties":{"content":{"type":"string"},"faqs":{"type":"array","items":{"type":"object","properties":{"q":{"type":"string"}}}}}}`, `{"editor":"post"}`, false)
	ep := r.ents.addEntity(82, sch, "Faq", "faq", entity.StatusPublished, `{"content":"Body","faqs":[{"q":"a"},{"q":"b"}]}`, t0)
	before, _ := r.ents.GetEntity(t.Context(), ep.ID)
	rec := r.post("/admin/entities/"+ep.ID.String()+"/edit", url.Values{"name": {"Faq"}, "version": {strconv.Itoa(before.Version)}, "_remove.attr.faqs": {"0"}})
	if rec.Code != 200 {
		t.Fatalf("remove button: %d %s", rec.Code, rec.Body.String())
	}
	after, _ := r.ents.GetEntity(t.Context(), ep.ID)
	if string(after.Attributes) != string(before.Attributes) || after.Version != before.Version {
		t.Errorf("stored post changed: %s", after.Attributes)
	}
}
