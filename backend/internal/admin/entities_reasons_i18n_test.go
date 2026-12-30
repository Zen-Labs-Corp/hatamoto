package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/authz"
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

func TestEntityReasonsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	t.Run("clauses", func(t *testing.T) {
		t.Parallel()
		l := (&Admin{deps: Deps{AdminLanguages: shippedLanguages(t)}}).adminLocalizerFor(context.Background(), nil, i18ntest.PseudoTag)
		for err, want := range map[error]string{
			&entity.SentForReviewError{ChangesetID: 1}:                        P("Sent for review."),
			entity.ErrReviewPending:                                           P("Another change to this entry is waiting for review."),
			entity.ErrReviewUnsupported:                                       P("this change cannot be sent for review."),
			entity.ErrReviewHold:                                              P("the review policy refused the change."),
			entity.ErrHasChildren:                                             P("it has child entities: move or delete them first."),
			entity.ErrEntityNotFound:                                          P("it no longer exists."),
			entity.ErrSlugAlreadyExists:                                       P("that slug is already used."),
			entity.ErrParentCycle:                                             P("the parent would make the entity its own ancestor."),
			entity.ErrParentTooDeep:                                           P("nesting would be too deep."),
			entity.ErrParentNotFound:                                          P("the parent no longer exists."),
			entity.ErrAuthorNotFound:                                          P("the author no longer exists."),
			entity.ErrScheduleInPast:                                          P("the scheduled time must be in the future."),
			errors.New("unrelated"):                                           P("something went wrong."),
			&entity.NotAllowedError{Action: authz.ActionEntityPublish}:        P("you cannot publish this entry: an editor or reviewer can publish it") + ".",
			&entity.NotAllowedError{Action: authz.ActionEntityUpdate}:         P("you cannot change this entry: authors edit their own content") + ".",
			&entity.NotAllowedError{Action: authz.ActionEntityCreate}:         P("you cannot create entries") + ".",
			&entity.NotAllowedError{Action: authz.ActionEntityDelete}:         P("you cannot delete this entry") + ".",
			&entity.NotAllowedError{Action: authz.ActionEntityUnpublish}:      P("you cannot unpublish this entry") + ".",
			&entity.NotAllowedError{Action: authz.ActionEntityVersionRestore}: P("you cannot restore versions of this entry") + ".",
			&entity.NotAllowedError{Action: authz.ActionEntityReviewRequest}:  P("you cannot send this entry for review") + ".",
			&entity.NotAllowedError{Action: authz.Action("other")}:            P("you cannot make this change") + ".",
		} {
			if got := entityErrorText(l, err); got != want {
				t.Errorf("entityErrorText(%v) = %q, want %q", err, got, want)
			}
		}
		// plugin and validation text passes through
		if got, want := entityErrorText(l, entity.ErrInvalidDoc), sentence(entity.ErrInvalidDoc.Error()); got != want {
			t.Errorf("invalid doc = %q, want %q", got, want)
		}
	})

	t.Run("parent field error", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		id := fid(11).String()
		rec := c.post("/admin/entities/"+id, url.Values{"name": {"Alpha service"}, "slug": {"alpha"}, "status": {"published"},
			"attr.summary": {"x"}, "parent": {id}})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("self parent = %d\n%s", rec.Code, firstLines(rec.Body.String(), 12))
		}
		has(t, rec.Body.String(), P("the parent would make the entity its own ancestor.")+".")
	})

	t.Run("bulk failure reason", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		c.a.deps.Content.Entities = statusFailing{EntityStore: c.a.deps.Content.Entities, err: entity.ErrAuthorNotFound}
		rec := c.post("/admin/entities/bulk", url.Values{"action": {"publish"}, "id": {fid(12).String()}})
		want := i18n.Format(P("{n} could not be changed: {reason}"), i18n.N(1),
			i18n.A("reason", P("the author no longer exists.")))
		if got := flashText(t, rec); !strings.Contains(got, want) {
			t.Errorf("bulk flash = %q, want it to hold %q", got, want)
		}
	})

	t.Run("not allowed page", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		c.a.deps.Content.Entities = statusFailing{EntityStore: c.a.deps.Content.Entities,
			err: &entity.NotAllowedError{Action: authz.ActionEntityPublish}}
		rec := c.post("/admin/entities/"+fid(12).String()+"/status", url.Values{"status": {"published"}})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("refused publish = %d", rec.Code)
		}
		body := rec.Body.String()
		has(t, body, P("Not allowed"), P("you cannot publish this entry: an editor or reviewer can publish it")+".")
		rec = c.do("POST", "/admin/entities/"+fid(12).String()+"/status", "owner-token", url.Values{"status": {"published"}}, map[string]string{"X-Hm-Fetch": "1"})
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), P("you cannot publish this entry: an editor or reviewer can publish it")) {
			t.Errorf("fetch refusal = %d, not in the pack: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("review refusal flash", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		c.a.deps.Content.Entities = statusFailing{EntityStore: c.a.deps.Content.Entities, err: entity.ErrReviewUnsupported}
		rec := c.post("/admin/entities/"+fid(12).String()+"/status", url.Values{"status": {"published"}})
		if got, want := flashText(t, rec), P("this change cannot be sent for review.")+"."; got != want {
			t.Errorf("refusal flash = %q, want %q", got, want)
		}
	})
}
