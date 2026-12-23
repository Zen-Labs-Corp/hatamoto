package admin

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/form"
)

func TestFormDuplicate(t *testing.T) {
	t.Parallel()

	g, ff, _ := newFormRig(t)
	fm := ff.addForm("Contact", contactFields...)
	fm.Settings = form.FormSettings{StoreSubmissions: true, SubmitButtonText: "Send", RateLimitPerHour: 5}
	post := func() *httptest.ResponseRecorder {
		return g.do("POST", "/admin/forms/design/"+fm.ID.String()+"/duplicate", "owner-token", url.Values{}, nil)
	}

	rec := post()
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("duplicate: %d %s", rec.Code, rec.Body.String())
	}
	var cp *form.Form
	for _, f := range ff.forms {
		if f.ID != fm.ID {
			cp = f
		}
	}
	if cp == nil || cp.Name != "Copy of Contact" || cp.Status != form.StatusInactive || cp.Slug == fm.Slug {
		t.Fatalf("copy: %+v", cp)
	}
	if len(cp.Fields) != len(fm.Fields) || cp.Settings.RateLimitPerHour != 5 {
		t.Errorf("fields or settings not copied: %+v", cp)
	}
	if loc := rec.Header().Get("Location"); loc != "/admin/forms/design/"+cp.ID.String()+"/settings" {
		t.Errorf("location %q", loc)
	}
	if fm.Status != form.StatusActive {
		t.Error("the original changed")
	}

	// A second copy needs another identifier.
	post()
	slugs := map[string]bool{}
	for _, f := range ff.forms {
		if slugs[f.Slug] {
			t.Errorf("slug %q used twice", f.Slug)
		}
		slugs[f.Slug] = true
	}
	if len(ff.forms) != 3 {
		t.Errorf("%d forms, want 3", len(ff.forms))
	}
}

func TestFormDuplicateNameCapAndUnknown(t *testing.T) {
	t.Parallel()

	g, ff, _ := newFormRig(t)
	fm := ff.addForm(strings.Repeat("é", 120), contactFields...)
	if rec := g.do("POST", "/admin/forms/design/"+fm.ID.String()+"/duplicate", "owner-token", url.Values{}, nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("duplicate: %d", rec.Code)
	}
	for _, f := range ff.forms {
		if f.ID != fm.ID && len([]rune(f.Name)) > 120 {
			t.Errorf("copy name has %d characters", len([]rune(f.Name)))
		}
	}
	if rec := g.do("POST", "/admin/forms/design/00000000-0000-0000-0000-000000000000/duplicate", "owner-token", url.Values{}, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown: %d", rec.Code)
	}
}

// The copy can be given its own identifier; an invalid or taken one duplicates
// nothing and says why.
func TestFormDuplicateWithIdentifier(t *testing.T) {
	t.Parallel()

	g, ff, _ := newFormRig(t)
	fm := ff.addForm("Contact", contactFields...)
	post := func(slug string) *httptest.ResponseRecorder {
		return g.do("POST", "/admin/forms/design/"+fm.ID.String()+"/duplicate", "owner-token", url.Values{"slug": {slug}}, nil)
	}
	page := g.do("GET", "/admin/forms/design/"+fm.ID.String()+"/settings", "owner-token", nil, nil).Body.String()
	for _, want := range []string{`id="fs-duplicate"`, `name="slug"`, `placeholder="copy-of-` + fm.Slug + `"`, `form="fs-duplicate"`} {
		if !strings.Contains(page, want) {
			t.Errorf("settings tab lacks %s", want)
		}
	}
	if rec := post("quote-request"); rec.Code != http.StatusSeeOther {
		t.Fatalf("duplicate: %d %s", rec.Code, rec.Body.String())
	}
	var cp *form.Form
	for _, f := range ff.forms {
		if f.ID != fm.ID {
			cp = f
		}
	}
	if cp == nil || cp.Slug != "quote-request" {
		t.Fatalf("copy: %+v", cp)
	}
	settings := "/admin/forms/design/" + fm.ID.String() + "/settings"
	for _, slug := range []string{"quote-request", "Quote Request", "a_b", strings.Repeat("a", 91)} {
		rec := post(slug)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != settings {
			t.Errorf("%q: %d %q, want back to the settings tab", slug, rec.Code, rec.Header().Get("Location"))
		}
	}
	if len(ff.forms) != 2 {
		t.Errorf("%d forms, want 2: a refused identifier must not make a copy", len(ff.forms))
	}
}
