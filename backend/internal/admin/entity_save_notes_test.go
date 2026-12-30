package admin

import (
	"encoding/base64"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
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
