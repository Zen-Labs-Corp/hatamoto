package admin

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestEntityLifecycleFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	t.Run("status", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) {
			c.ents.addEntity(60, c.service, "Fresh draft", "untitled-ab12cd34", entity.StatusDraft, `{"summary":"x"}`, t0)
		})
		rec := c.post("/admin/entities/"+fid(11).String()+"/status", url.Values{"status": {"draft"}})
		if got, want := flashText(t, rec), P("Status changed to draft."); got != want {
			t.Errorf("status flash = %q, want %q", got, want)
		}
		rec = c.post("/admin/entities/"+fid(12).String()+"/status", url.Values{"status": {"archived"}})
		if got, want := flashText(t, rec), P("Status changed to archived."); got != want {
			t.Errorf("archive flash = %q, want %q", got, want)
		}
		rec = c.post("/admin/entities/"+fid(12).String()+"/status", url.Values{"status": {"bogus"}})
		body := rec.Body.String()
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("bogus status = %d", rec.Code)
		}
		has(t, body, P("Invalid status"), P("Choose published, draft or archived."))
		rec = c.post("/admin/entities/"+fid(60).String()+"/status", url.Values{"status": {"published"}})
		if got, want := flashText(t, rec), P("Change the generated address (untitled-...) under Details before publishing."); got != want {
			t.Errorf("generated address flash = %q, want %q", got, want)
		}
		rec = c.post("/admin/entities/"+fid(99).String()+"/status", url.Values{"status": {"draft"}})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("unknown entity = %d", rec.Code)
		}
		has(t, rec.Body.String(), P("Entity not found"))
	})

	t.Run("duplicate", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) {
			c.a.deps.Content.Duplicator = &fakeDuplicator{ents: c.ents}
			person := c.ents.addSchema(9, "Person", "person", `{"type":"object"}`, `{}`, true)
			c.ents.addEntity(70, person, "Ada", "ada", entity.StatusPublished, `{}`, t0)
		})
		rec := c.post("/admin/entities/"+fid(14).String()+"/duplicate", url.Values{})
		if got, want := flashText(t, rec), i18n.Format(P("Copied. This is a draft copy of “{name}”."), i18n.A("name", "About us")); got != want {
			t.Errorf("copied flash = %q, want %q", got, want)
		}
		rec = c.post("/admin/entities/"+fid(70).String()+"/duplicate", url.Values{})
		if got, want := flashText(t, rec), P("This kind of entry cannot be duplicated."); got != want {
			t.Errorf("unsupported flash = %q, want %q", got, want)
		}
	})

	t.Run("delete", func(t *testing.T) {
		t.Parallel()
		c, control := pseudoEditorRig(t, func(c *contentRig) {
			child := c.ents.addEntity(61, c.service, "Child", "child", entity.StatusDraft, `{"summary":"x"}`, t0)
			child.ParentID = ptr(fid(12))
		})
		body := c.do("GET", "/admin/entities/"+fid(11).String()+"/delete", "owner-token", nil, nil).Body.String()
		wantOwn(t, body, control, "The entity and its version history will be deleted. This cannot be undone.")
		has(t, body, escaped("Delete “{name}”?", i18n.A("name", "Alpha service")))
		wantAt(t, body, `<span>`, "Delete entity", "</span>")
		rec := c.post("/admin/entities/"+fid(12).String()+"/delete", url.Values{})
		if got, want := flashText(t, rec), P("That entity has child entities: move or delete them first."); got != want {
			t.Errorf("children flash = %q, want %q", got, want)
		}
		rec = c.post("/admin/entities/"+fid(13).String()+"/delete", url.Values{})
		if got, want := flashText(t, rec), P("Entity deleted."); got != want {
			t.Errorf("deleted flash = %q, want %q", got, want)
		}
	})

	t.Run("draft", func(t *testing.T) {
		t.Parallel()
		r := newDraftRig(t)
		pseudoDefault(t, r.rig)
		rec := r.do("POST", "/admin/entities/drafts", "owner-token", url.Values{"type": {"post"}}, nil)
		if got, want := flashText(t, rec), P("Draft created. Start writing below."); got != want {
			t.Errorf("draft flash = %q, want %q", got, want)
		}
		rec = r.do("POST", "/admin/entities/drafts", "owner-token", url.Values{"type": {"nope"}}, nil)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), escaped("Choose a post or a page to start.")) {
			t.Errorf("unknown type = %d\n%s", rec.Code, firstLines(rec.Body.String(), 12))
		}
	})
}
