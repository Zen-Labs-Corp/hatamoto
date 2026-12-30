package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/refindex"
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

	t.Run("duplicate failure reason", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) {
			c.a.deps.Content.Duplicator = dupRefuses{entity.ErrParentNotFound}
		})
		rec := c.post("/admin/entities/"+fid(11).String()+"/duplicate", url.Values{})
		want := i18n.Format(P("The copy could not be created: {reason}"), i18n.A("reason", P("the parent no longer exists.")))
		if got := flashText(t, rec); got != want {
			t.Errorf("duplicate flash = %q, want %q", got, want)
		}
	})

	t.Run("name field review error", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		c.a.deps.Content.Entities = updateRefuses{EntityStore: c.a.deps.Content.Entities, err: entity.ErrReviewUnsupported}
		rec := c.post("/admin/entities/"+fid(11).String(), url.Values{"name": {"Alpha service"}, "slug": {"alpha"}, "status": {"published"},
			"attr.summary": {"x"}})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("refused save = %d\n%s", rec.Code, firstLines(rec.Body.String(), 12))
		}
		has(t, rec.Body.String(), P("this change cannot be sent for review.")+".")
	})

	t.Run("draft failure reason", func(t *testing.T) {
		t.Parallel()
		r := newDraftRig(t)
		pseudoDefault(t, r.rig)
		r.a.deps.Content.Entities = createRefuses{EntityStore: r.a.deps.Content.Entities, err: entity.ErrReviewHold}
		rec := r.do("POST", "/admin/entities/drafts", "owner-token", url.Values{"type": {"post"}}, nil)
		want := i18n.Format(P("The draft could not be created: {reason}"), i18n.A("reason", sentence(P("the review policy refused the change."))))
		if got := flashText(t, rec); got != want {
			t.Errorf("draft flash = %q, want %q", got, want)
		}
	})

	t.Run("unpublish note not allowed", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) { c.a.deps.Content.Unpublish = unpublishRefused{c.unpub} })
		at := time.Now().UTC().Add(72 * time.Hour).Format(scheduleLayout)
		rec := c.post("/admin/entities", url.Values{"type": {"service"}, "name": {"Fresh service"}, "slug": {"fresh"}, "status": {"published"},
			"attr.summary": {"S"}, "unpublish_at": {at}})
		if got, want := flashText(t, rec), P("you cannot unpublish this entry"); !strings.Contains(got, want) {
			t.Errorf("flash = %q, want it to hold %q", got, want)
		}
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

func TestEntityUsageFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	rowConfirm := func(t *testing.T, body, name string) string {
		t.Helper()
		return rowOf(t, body, name)
	}
	more := func(list string, n int) string {
		return i18n.Format(P("{list} and {n} more"), i18n.A("list", list), i18n.N(n))
	}

	t.Run("row confirms", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			n    int
			text string
		}{{2, "“{name}” is used in {n} places."}, {1, "“{name}” is used in {n} place."}} {
			c, _ := pseudoEditorRig(t, func(c *contentRig) { c.a.deps.Content.EntryRefs = usageCounts(map[int]int{11: tc.n}) })
			body := c.do("GET", "/admin/entities?type=service&status=published", "owner-token", nil, nil).Body.String()
			want := `data-hm-confirm="` + escaped(tc.text, i18n.A("name", "Alpha service"), i18n.N(tc.n))
			if got := rowConfirm(t, body, "Alpha service"); strings.Count(got, want) != 2 { // unpublish and delete
				t.Errorf("n=%d: row misses %q twice", tc.n, want)
			}
		}
	})

	t.Run("row unpublish lists the uses", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) {
			f := usageCounts(map[int]int{11: 7})
			f.uses = []refindex.UseView{pageUse(12), pageUse(13), {Kind: refindex.KindMenuItem, UserID: "main", Name: "Main menu", Detail: "Hours"}}
			f.total = 7
			c.a.deps.Content.EntryRefs = f
		})
		body := c.do("GET", "/admin/entities?type=service&status=published", "owner-token", nil, nil).Body.String()
		list := more(P("Page")+" Page, "+P("Page")+" Page, "+P("Menu")+" Main menu (Hours)", 4)
		want := escaped("“{name}” is used in {n} places: {list}.", i18n.A("name", "Alpha service"), i18n.N(7), i18n.A("list", list))
		if got := rowConfirm(t, body, "Alpha service"); !strings.Contains(got, want) {
			t.Errorf("row misses %q\n%s", want, got)
		}
	})

	t.Run("bulk confirm", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) { c.a.deps.Content.EntryRefs = usageCounts(map[int]int{11: 2, 12: 3}) })
		rec := c.post("/admin/entities/bulk", url.Values{"action": {"draft"}, "id": {fid(11).String(), fid(12).String(), fid(13).String()}})
		want := escaped("{n} of the selected entries are used in {places}.", i18n.N(2), i18n.A("places", i18n.Format(P("{n} places"), i18n.N(5))))
		has(t, rec.Body.String(), want)

		c, _ = pseudoEditorRig(t, func(c *contentRig) { c.a.deps.Content.EntryRefs = usageCounts(map[int]int{11: 1}) })
		rec = c.post("/admin/entities/bulk", url.Values{"action": {"archive"}, "id": {fid(11).String(), fid(13).String()}})
		want = escaped("{n} of the selected entry is used in {places}.", i18n.N(1), i18n.A("places", i18n.Format(P("{n} place"), i18n.N(1))))
		has(t, rec.Body.String(), want)
	})

	t.Run("delete confirms", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) {
			c.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{pageUse(14), pageUse(12)}}
		})
		body := c.do("GET", "/admin/entities/"+fid(11).String()+"/delete", "owner-token", nil, nil).Body.String()
		list := i18n.Format(P("{list} and {last}"), i18n.A("list", "/services/about"), i18n.A("last", "/services/beta"))
		has(t, body, escaped("Used in {n} places: {list}.", i18n.N(2), i18n.A("list", list)))

		c, _ = pseudoEditorRig(t, func(c *contentRig) {
			c.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{pageUse(14)}}
		})
		body = c.do("GET", "/admin/entities/"+fid(11).String(), "owner-token", nil, nil).Body.String()
		has(t, body, `data-hm-confirm="`+escaped("Used in {n} place: {list}.", i18n.N(1), i18n.A("list", "/services/about")))
	})

	t.Run("every page uses", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) {
			c.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{{Kind: refindex.KindThemeSetting, UserID: "bold", FieldPath: "footer", Name: "bold"}}}
		})
		body := c.do("GET", "/admin/entities/"+fid(11).String()+"/delete", "owner-token", nil, nil).Body.String()
		has(t, body, escaped("Used in {n} place: {list}.", i18n.N(1), i18n.A("list", i18n.Format(P("Theme “{name}” settings"), i18n.A("name", "bold")))))
	})

	t.Run("copy again", func(t *testing.T) {
		t.Parallel()
		l := (&Admin{deps: Deps{AdminLanguages: shippedLanguages(t)}}).adminLocalizerFor(context.Background(), nil, i18ntest.PseudoTag)
		if got, want := nothingCopied(l, 1, 0, "fr", msgEntitiesCopyNoneOneEntry), i18n.Format(P("Nothing copied: the entry already has a {tag} copy."), i18n.A("tag", "fr")); got != want {
			t.Errorf("list copy-again = %q, want %q", got, want)
		}
		if got, want := nothingCopied(l, 1, 0, "fr", msgEntitiesCopyNoneOne), i18n.Format(P("Nothing copied: the page already has a {tag} copy."), i18n.A("tag", "fr")); got != want {
			t.Errorf("start-page copy-again = %q, want %q", got, want)
		}
		if got, want := nothingCopied(l, 0, 1, "fr", msgEntitiesCopyNoneOneEntry), i18n.Format(P("Nothing copied: {n} already has a {tag} copy or cannot be copied."), i18n.N(1), i18n.A("tag", "fr")); got != want {
			t.Errorf("mixed one = %q, want %q", got, want)
		}
	})
}

// dupRefuses is a duplicator that fails every copy with err.
type dupRefuses struct{ err error }

func (d dupRefuses) Duplicate(context.Context, uuid.UUID, uuid.UUID) (*entity.Entity, error) {
	return nil, d.err
}

// createRefuses fails every create with err.
type createRefuses struct {
	EntityStore
	err error
}

func (s createRefuses) CreateEntity(context.Context, *uuid.UUID, *entity.CreateEntityInput) (*entity.Entity, error) {
	return nil, s.err
}

// unpublishRefused refuses to store a schedule, as the service does for a
// person without the right to unpublish.
type unpublishRefused struct{ *fakeUnpublish }

func (unpublishRefused) SetUnpublish(context.Context, uuid.UUID, time.Time, string) error {
	return &entity.NotAllowedError{Action: authz.ActionEntityUnpublish}
}
