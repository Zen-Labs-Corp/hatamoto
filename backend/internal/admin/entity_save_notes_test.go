package admin

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/user"
)

func TestSaveNotesKind(t *testing.T) {
	t.Parallel()
	sent := saveNote{text: "a", sent: true}
	failed := saveNote{text: "b", failed: true}
	plain := saveNote{text: "c"}
	for _, tc := range []struct {
		name         string
		notes        saveNotes
		save, create string
	}{
		{"empty", nil, "success", "success"},
		{"sent only", saveNotes{sent, sent}, "success", "success"},
		{"sent and failed", saveNotes{sent, failed}, "error", "error"},
		{"plain note", saveNotes{plain}, "error", "success"},
		{"failed", saveNotes{failed}, "error", "error"},
	} {
		if got := tc.notes.saveKind(); got != tc.save {
			t.Errorf("%s: saveKind = %s, want %s", tc.name, got, tc.save)
		}
		if got := tc.notes.createKind(); got != tc.create {
			t.Errorf("%s: createKind = %s, want %s", tc.name, got, tc.create)
		}
	}
	if got := (saveNotes{sent, plain}).String(); got != "a c" {
		t.Errorf("String = %q", got)
	}
}

// saveFlashOf is the flash a response set.
func saveFlashOf(t *testing.T, rec *httptest.ResponseRecorder) Flash {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name != flashCookie || c.MaxAge < 0 {
			continue
		}
		raw, _, _ := strings.Cut(c.Value, ".")
		b, err := base64.RawURLEncoding.DecodeString(raw)
		if err != nil {
			t.Fatal(err)
		}
		var f Flash
		if err := jsonx.Unmarshal(b, &f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	t.Fatal("no flash cookie set")
	return Flash{}
}

func TestEntitySaveFlashKind(t *testing.T) {
	t.Parallel()
	createForm := func(extra url.Values) url.Values {
		f := url.Values{"type": {"service"}, "name": {"Fresh service"}, "slug": {"fresh"}, "status": {"published"}, "attr.summary": {"S"}, "_terms": {"1"}}
		for k, v := range extra {
			f[k] = v
		}
		return f
	}
	t.Run("create by an editor: terms refused is a success", func(t *testing.T) {
		c := newContentRig(t)
		rec := c.do("POST", "/admin/entities", "editor-token", createForm(url.Values{"new_term_name": {"Sneaky"}}), nil)
		f := saveFlashOf(t, rec)
		if f.Message != "Entity created. Only owners can create terms." || f.Kind != "success" {
			t.Errorf("flash = %+v", f)
		}
	})
	t.Run("create with a term that cannot be created is an error", func(t *testing.T) {
		c := newContentRig(t)
		rec := c.post("/admin/entities", createForm(url.Values{"new_term_name": {"Odd"}, "new_term_kind": {"Not A Kind"}}))
		f := saveFlashOf(t, rec)
		if f.Message != "Entity created. The new term could not be created." || f.Kind != "error" {
			t.Errorf("flash = %+v", f)
		}
	})
	t.Run("save with a term that cannot be created is an error", func(t *testing.T) {
		c := newContentRig(t)
		rec := c.post("/admin/entities/"+fid(11).String(), url.Values{"name": {"Alpha service"}, "slug": {"alpha"}, "status": {"published"},
			"attr.summary": {"S"}, "_terms": {"1"}, "new_term_name": {"Odd"}, "new_term_kind": {"Not A Kind"}})
		f := saveFlashOf(t, rec)
		if f.Message != "Saved. The new term could not be created." || f.Kind != "error" {
			t.Errorf("flash = %+v", f)
		}
	})
	// The create path is where the failed flag alone decides the kind.
	t.Run("create with a refused status is an error", func(t *testing.T) {
		c := newContentRig(t)
		c.a.deps.Content.Entities = statusFailing{EntityStore: c.a.deps.Content.Entities, err: entity.ErrNotAllowed}
		f := saveFlashOf(t, c.post("/admin/entities", createForm(nil)))
		if !strings.HasPrefix(f.Message, "Entity created. The status could not be set: ") || f.Kind != "error" {
			t.Errorf("flash = %+v", f)
		}
	})
	t.Run("create on a branch: status is live-only, a success", func(t *testing.T) {
		c := newContentRig(t)
		c.a.deps.Content.Entities = statusFailing{EntityStore: c.a.deps.Content.Entities, err: ErrBranchUnsupported}
		f := saveFlashOf(t, c.post("/admin/entities", createForm(nil)))
		if f.Message != "Entity created. Switch to Live to change this." || f.Kind != "success" {
			t.Errorf("flash = %+v", f)
		}
	})
	t.Run("create with an unpublish that is not allowed is a success", func(t *testing.T) {
		c := newContentRig(t)
		c.a.deps.Content.Unpublish = refusingUnpublish{c.unpub}
		at := time.Now().UTC().Add(72 * time.Hour).Format(scheduleLayout)
		f := saveFlashOf(t, c.post("/admin/entities", createForm(url.Values{"unpublish_at": {at}})))
		if want := "Entity created. " + sentence(entity.ErrNotAllowed.Error()); f.Message != want || f.Kind != "success" {
			t.Errorf("flash = %+v", f)
		}
	})
	t.Run("create with terms that cannot be saved is an error", func(t *testing.T) {
		c := newContentRig(t)
		c.a.deps.Content.Terms = termsNotSaved{c.terms}
		f := saveFlashOf(t, c.post("/admin/entities", createForm(nil)))
		if f.Message != "Entity created. The terms could not be saved." || f.Kind != "error" {
			t.Errorf("flash = %+v", f)
		}
	})
	t.Run("save by an editor: terms refused is an error", func(t *testing.T) {
		c := newContentRig(t)
		rec := c.do("POST", "/admin/entities/"+fid(11).String(), "editor-token", url.Values{"name": {"Alpha service"}, "slug": {"alpha"}, "status": {"published"},
			"attr.summary": {"S"}, "_terms": {"1"}, "new_term_name": {"Sneaky"}}, nil)
		f := saveFlashOf(t, rec)
		if f.Message != "Saved. Only owners can create terms." || f.Kind != "error" {
			t.Errorf("flash = %+v", f)
		}
	})
	t.Run("save staged for review is a success", func(t *testing.T) {
		rv := &fakeReviewFlow{held: true}
		c, users, held := newReviewEditorRig(t, rv)
		*held = true
		author := users[user.RoleAuthor]
		e := c.entityBy(author, entity.StatusDraft)
		path := "/admin/entities/" + e.ID.String()
		tok := c.freshToken(author.ID)
		form := parseForm(t, c.get(t, tok, path, ""))
		form.Set("status", "published")
		f := saveFlashOf(t, c.do("POST", path, tok, form, nil))
		if f.Message != "Saved. Sent for review." || f.Kind != "success" {
			t.Errorf("flash = %+v", f)
		}
	})
}

// statusFailing refuses every status change with err.
type statusFailing struct {
	EntityStore
	err error
}

func (s statusFailing) UpdateEntityStatus(context.Context, uuid.UUID, *uuid.UUID, entity.EntityStatus) (*entity.Entity, error) {
	return nil, s.err
}

// refusingUnpublish is not allowed to store a schedule.
type refusingUnpublish struct{ *fakeUnpublish }

func (refusingUnpublish) SetUnpublish(context.Context, uuid.UUID, time.Time, string) error {
	return entity.ErrNotAllowed
}

// termsNotSaved cannot store an entity's terms.
type termsNotSaved struct{ *fakeTerms }

func (termsNotSaved) ReplaceEntityTerms(context.Context, uuid.UUID, []uuid.UUID) error {
	return errors.New("no")
}

// failingAuthors cannot create an author.
type failingAuthors struct{ *fakeAuthors }

func (failingAuthors) Resolve(context.Context, string) (entity.Byline, error) {
	return entity.Byline{}, errors.New("no")
}

// failingUnpublish cannot store a schedule.
type failingUnpublish struct{ *fakeUnpublish }

func (failingUnpublish) SetUnpublish(context.Context, uuid.UUID, time.Time, string) error {
	return errors.New("no")
}

func TestEntitySaveFlashesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	createForm := func(extra url.Values) url.Values {
		f := url.Values{"type": {"service"}, "name": {"Fresh service"}, "slug": {"fresh"}, "status": {"published"}, "attr.summary": {"S"}, "_terms": {"1"}}
		for k, v := range extra {
			f[k] = v
		}
		return f
	}
	saveForm := func(extra url.Values) url.Values {
		f := url.Values{"name": {"Alpha service"}, "slug": {"alpha"}, "status": {"published"}, "attr.summary": {"S"}, "_terms": {"1"}}
		for k, v := range extra {
			f[k] = v
		}
		return f
	}
	for _, tc := range []struct {
		name  string
		token string
		path  string
		form  url.Values
		prep  func(*contentRig)
		want  string
		kind  string
	}{
		{"created", "owner-token", "/admin/entities", createForm(nil), nil, P("Entity created."), "success"},
		{"saved", "owner-token", "/admin/entities/" + fid(11).String(), saveForm(nil), nil, P("Saved."), "success"},
		{"term not created", "owner-token", "/admin/entities", createForm(url.Values{"new_term_name": {"Odd"}, "new_term_kind": {"Not A Kind"}}), nil,
			P("Entity created.") + " " + P("The new term could not be created."), "error"},
		{"term exists", "owner-token", "/admin/entities/" + fid(11).String(), saveForm(url.Values{"new_term_name": {"News"}, "new_term_kind": {"category"}}), nil,
			P("Saved.") + " " + i18n.Format(P("The term “{name}” already exists: tick it in the list."), i18n.A("name", "News")), "error"},
		{"owners create terms", "editor-token", "/admin/entities", createForm(url.Values{"new_term_name": {"Sneaky"}}), nil,
			P("Entity created.") + " " + P("Only owners can create terms."), "success"},
		{"author not created", "owner-token", "/admin/entities", createForm(url.Values{"new_author": {"Grace Hopper"}}),
			func(c *contentRig) { c.a.deps.Content.Authors = failingAuthors{c.authors} },
			P("Entity created.") + " " + P("The new author could not be created, so the author was left as it was."), "error"},
		{"unpublish not saved", "owner-token", "/admin/entities/" + fid(11).String(),
			saveForm(url.Values{"unpublish_at": {time.Now().UTC().Add(72 * time.Hour).Format(scheduleLayout)}}),
			func(c *contentRig) { c.a.deps.Content.Unpublish = failingUnpublish{c.unpub} },
			P("Saved.") + " " + P("The scheduled unpublish could not be saved."), "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := pseudoEditorRig(t, tc.prep)
			f := saveFlashOf(t, c.do("POST", tc.path, tc.token, tc.form, nil))
			if f.Message != tc.want || f.Kind != tc.kind {
				t.Errorf("flash = %+v, want %s %q", f, tc.kind, tc.want)
			}
		})
	}

	t.Run("sent for review", func(t *testing.T) {
		c, users, held := newReviewEditorRig(t, &fakeReviewFlow{held: true})
		pseudoDefault(t, c.rig)
		*held = true
		author := users[user.RoleAuthor]
		e := c.entityBy(author, entity.StatusDraft)
		path := "/admin/entities/" + e.ID.String()
		tok := c.freshToken(author.ID)
		form := parseForm(t, c.get(t, tok, path, ""))
		form.Set("status", "published")
		f := saveFlashOf(t, c.do("POST", path, tok, form, nil))
		if want := P("Saved.") + " " + P("Sent for review."); f.Message != want || f.Kind != "success" {
			t.Errorf("flash = %+v, want %q", f, want)
		}

		e = c.entityBy(author, entity.StatusPublished)
		path = "/admin/entities/" + e.ID.String()
		form = parseForm(t, c.get(t, tok, path, ""))
		form.Set("name", "Changed by author")
		f = saveFlashOf(t, c.do("POST", path, tok, form, nil))
		if want := P("Sent for review. It goes live when a reviewer approves it."); f.Message != want || f.Kind != "success" {
			t.Errorf("flash = %+v, want %q", f, want)
		}
	})

	t.Run("own change waiting", func(t *testing.T) {
		c, users, held := newReviewEditorRig(t, &fakeReviewFlow{held: true})
		c.a.deps.Review = &ownPendingFlow{fakeReviewFlow{held: true}}
		pseudoDefault(t, c.rig)
		*held = true
		author := users[user.RoleAuthor]
		e := c.entityBy(author, entity.StatusPublished)
		form := url.Values{"title": {"Typed title"}, "orig_title": {""}, "description": {""}, "orig_description": {""}, "orig_noindex": {""}}
		rec := c.do("POST", "/admin/entities/"+e.ID.String()+"/seo", c.freshToken(author.ID), form, map[string]string{"Accept": "application/json"})
		if r := decodeSEOReply(t, rec); r.Message != P("You have a change waiting for review on this entry. Edit it in the editor, or withdraw it first, so it is not replaced.") {
			t.Errorf("message = %q", r.Message)
		}
	})

	t.Run("page is yours now", func(t *testing.T) {
		c, _ := ownershipRig(t)
		pseudoDefault(t, c.rig)
		c.a.deps.Growth.Plugins = &fakePlugins{list: []PluginInfo{{Name: "demo", Runs: []RunDecl{{Name: "sync", Title: "Demo Import"}}}}}
		c.ents.tookOwnership = true
		c.a.deps.Content.Ownership.(*fakeOwnership).own = yoursOwnership
		f := saveFlashOf(t, c.post("/admin/entities/"+fid(12).String(), url.Values{"name": {"Beta renamed"}, "slug": {"beta"}, "status": {"draft"}, "attr.summary": {"New"}}))
		want := P("Saved.") + " " + i18n.Format(P("This page is yours now, so {plugin} no longer updates it."), i18n.A("plugin", "Demo Import"))
		if f.Message != want || f.Kind != "success" {
			t.Errorf("flash = %+v, want %q", f, want)
		}
	})
}
