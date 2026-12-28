package admin

import (
	"strings"
	"testing"

	"net/url"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/i18nstore"
)

func profileLanguageRig(t *testing.T) (*ownerRig, *fakeLangSaver) {
	t.Helper()
	g, _ := newProfileRig(t)
	saver := &fakeLangSaver{}
	g.a.deps.AdminLanguages, g.a.deps.AdminLanguageSaver = shippedLanguages(t), saver
	return g, saver
}

func profileBody(t *testing.T, g *ownerRig) string {
	t.Helper()
	rec := g.do("GET", "/admin/profile", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET /admin/profile = %d\n%s", rec.Code, rec.Body)
	}
	return rec.Body.String()
}

func TestProfileLanguageCard(t *testing.T) {
	t.Parallel()

	g, _ := profileLanguageRig(t)
	body := profileBody(t, g)
	for _, want := range []string{`id="admin-language"`, `value=""`, `value="en"`, `value="en-XA"`, `value="en-Arab-XB"`, `action="/admin/profile/language"`} {
		if !strings.Contains(body, want) {
			t.Errorf("profile lacks %q", want)
		}
	}
	a11yOK(t, body)
}

func TestProfileLanguageHidden(t *testing.T) {
	t.Parallel()

	plain, _ := newProfileRig(t)
	if strings.Contains(profileBody(t, plain), "admin-language") {
		t.Error("card shown without the language deps")
	}

	g, _ := newProfileRig(t)
	g.a.deps.AdminLanguages = i18nstore.NewStaticAdmin(i18n.Public(), i18n.Admin(), nil)
	g.a.deps.AdminLanguageSaver = &fakeLangSaver{}
	if strings.Contains(profileBody(t, g), "admin-language") {
		t.Error("card shown with nothing but English offered")
	}
}

func TestProfileLanguageSave(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ post, want string }{{"en-XA", "en-XA"}, {"", ""}, {"en", "en"}} {
		g, saver := profileLanguageRig(t)
		rec := g.do("POST", "/admin/profile/language", "owner-token", url.Values{"language": {tc.post}}, nil)
		if rec.Code != 303 {
			t.Fatalf("POST %q = %d\n%s", tc.post, rec.Code, rec.Body)
		}
		if got, ok := saver.user[g.owner.ID]; !ok || got != tc.want {
			t.Errorf("POST %q stored %q (written %v), want %q", tc.post, got, ok, tc.want)
		}
	}
}

func TestProfileLanguageRefused(t *testing.T) {
	t.Parallel()

	for _, bad := range []string{"fr", "bad tag!"} {
		g, saver := profileLanguageRig(t)
		rec := g.do("POST", "/admin/profile/language", "owner-token", url.Values{"language": {bad}}, nil)
		if rec.Code != 422 {
			t.Errorf("POST %q = %d, want 422", bad, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Choose one of the listed languages.") {
			t.Errorf("POST %q: no field error", bad)
		}
		if saver.calls != 0 {
			t.Errorf("POST %q wrote %d times", bad, saver.calls)
		}
	}
}

// ISC-10: a chosen pack serves the page text end to end.
func TestProfileLanguageServesPackText(t *testing.T) {
	t.Parallel()

	g, _ := profileLanguageRig(t)
	g.owner.Language = ptr(i18ntest.PseudoTag)
	body := profileBody(t, g)
	if !strings.Contains(body, `<html lang="en-XA"`) {
		t.Error("page is not lang en-XA")
	}
	if !strings.Contains(body, i18ntest.Pseudo("Admin language")) {
		t.Error("card title not in pseudo form")
	}
}

func TestProfileLanguageGoneNotice(t *testing.T) {
	t.Parallel()

	g, _ := profileLanguageRig(t)
	g.owner.Language = ptr("fr")
	body := profileBody(t, g)
	if !strings.Contains(body, "French has no admin text now, so English is used.") {
		t.Errorf("no notice:\n%s", body)
	}
	if !strings.Contains(body, `<html lang="en"`) {
		t.Error("page is not lang en")
	}
}

// A stored tag whose pack is gone stays selected, and a plain Save keeps it.
func TestProfileLanguageGoneKeepsChoice(t *testing.T) {
	t.Parallel()

	g, saver := profileLanguageRig(t)
	g.owner.Language = ptr("fr")
	if body := profileBody(t, g); !strings.Contains(body, `<option value="fr" selected`) {
		t.Errorf("stored fr is not selected:\n%s", body)
	}
	rec := g.do("POST", "/admin/profile/language", "owner-token", url.Values{"language": {"fr"}}, nil)
	if rec.Code != 303 {
		t.Fatalf("POST unchanged fr = %d\n%s", rec.Code, rec.Body)
	}
	if got := saver.user[g.owner.ID]; got != "fr" {
		t.Errorf("stored %q, want fr", got)
	}
}
