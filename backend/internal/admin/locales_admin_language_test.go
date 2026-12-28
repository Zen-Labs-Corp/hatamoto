package admin

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/i18nstore"
)

func adminLanguageRig(t *testing.T) (*ownerRig, *fakeSite, *fakeLangSaver, *[]AuditEvent) {
	t.Helper()
	g, site := localeFixture(t)
	saver := &fakeLangSaver{}
	g.a.deps.AdminLanguages, g.a.deps.AdminLanguageSaver = shippedLanguages(t), saver
	events := new([]AuditEvent)
	g.a.deps.Audit = func(_ context.Context, e AuditEvent) { *events = append(*events, e) }
	return g, site, saver, events
}

func postAdminLanguage(g *ownerRig, token, tag string) (int, string) {
	rec := g.do("POST", "/admin/settings/locales/admin-language", token, url.Values{"admin_language": {tag}}, nil)
	return rec.Code, rec.Body.String()
}

func TestAdminLanguageDefaultCard(t *testing.T) {
	t.Parallel()

	g, _, _, _ := adminLanguageRig(t)
	body := localesBody(t, g)
	for _, want := range []string{`id="admin-language"`, `value="en" checked`, `value="en-XA"`, `value="en-Arab-XB"`} {
		if !strings.Contains(body, want) {
			t.Errorf("locales lacks %q", want)
		}
	}
	if strings.Contains(body, "Install a language pack that includes admin text") {
		t.Error("hint shown while languages are offered")
	}
	a11yOK(t, body)
}

func TestAdminLanguageDefaultHint(t *testing.T) {
	t.Parallel()

	g, _, _, _ := adminLanguageRig(t)
	g.a.deps.AdminLanguages = i18nstore.NewStaticAdmin(i18n.Public(), i18n.Admin(), nil)
	body := localesBody(t, g)
	for _, want := range []string{"Install a language pack that includes admin text", `href="/admin/settings/locales#language-packs"`} {
		if !strings.Contains(body, want) {
			t.Errorf("locales lacks %q", want)
		}
	}
	a11yOK(t, body)
}

func TestAdminLanguageDefaultHidden(t *testing.T) {
	t.Parallel()

	g, _ := localeFixture(t)
	if strings.Contains(localesBody(t, g), `id="admin-language"`) {
		t.Error("card shown without the language deps")
	}
	if code, _ := postAdminLanguage(g, "owner-token", "en-XA"); code != 404 {
		t.Errorf("POST without deps = %d, want 404", code)
	}
}

func TestAdminLanguageDefaultSave(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ post, want string }{{"en-XA", "en-XA"}, {"en", ""}} {
		g, _, saver, events := adminLanguageRig(t)
		if code, body := postAdminLanguage(g, "owner-token", tc.post); code != 303 {
			t.Fatalf("POST %q = %d\n%s", tc.post, code, body)
		}
		if saver.site == nil || *saver.site != tc.want {
			t.Errorf("POST %q stored %v, want %q", tc.post, saver.site, tc.want)
		}
		if len(*events) != 1 || (*events)[0].Action != AuditSettingsUpdated || (*events)[0].Target != "admin_language" {
			t.Errorf("POST %q audit = %+v", tc.post, *events)
		}
	}
}

func TestAdminLanguageDefaultRefused(t *testing.T) {
	t.Parallel()

	g, _, saver, events := adminLanguageRig(t)
	code, body := postAdminLanguage(g, "owner-token", "fr")
	if code != 422 || !strings.Contains(body, "Choose one of the listed languages.") {
		t.Errorf("POST fr = %d, want 422 with the field error", code)
	}
	if saver.calls != 0 || len(*events) != 0 {
		t.Errorf("a refusal wrote: calls=%d audit=%d", saver.calls, len(*events))
	}
}

func TestAdminLanguageDefaultOwnerOnly(t *testing.T) {
	t.Parallel()

	g, _, saver, _ := adminLanguageRig(t)
	if code, _ := postAdminLanguage(g, "editor-token", "en-XA"); code != 403 {
		t.Errorf("editor POST = %d, want 403", code)
	}
	if saver.calls != 0 {
		t.Error("an editor wrote the default")
	}
}

func TestAdminLanguageDefaultGoneNotice(t *testing.T) {
	t.Parallel()

	g, site, _, _ := adminLanguageRig(t)
	site.cfg.AdminLanguage = "fr"
	body := localesBody(t, g)
	if !strings.Contains(body, "French has no admin text now, so English is used.") {
		t.Error("no notice for a default without a pack")
	}
	if !strings.Contains(body, `value="en" checked`) {
		t.Error("English is not checked")
	}
}

// The sign-in page follows the site default: step 3 wiring seen through the card's value.
func TestAdminLanguageDefaultSignIn(t *testing.T) {
	t.Parallel()

	g, site, _, _ := adminLanguageRig(t)
	site.cfg.AdminLanguage = i18ntest.PseudoTag
	if body := g.do("GET", "/admin/login", "", nil, nil).Body.String(); !strings.Contains(body, `<html lang="en-XA"`) {
		t.Error("sign-in page does not follow the site default")
	}
}

// The notice names what followers of the default get (English), not the
// viewing owner's own language.
func TestAdminLanguageDefaultGoneNoticeOwnLanguage(t *testing.T) {
	t.Parallel()

	g, site, _, _ := adminLanguageRig(t)
	site.cfg.AdminLanguage = "fr"
	g.owner.Language = ptr(i18ntest.PseudoTag)
	// The owner reads the page in pseudo text, so the sentence is accented.
	if body := localesBody(t, g); !strings.Contains(body, "šó "+i18ntest.Pseudo("English")+" íš úšéd.") {
		t.Errorf("notice does not name English:\n%s", body)
	}
}

// A refused choice ties the radio group to the error summary.
func TestAdminLanguageDefaultRefusedDescribedBy(t *testing.T) {
	t.Parallel()

	g, _, _, _ := adminLanguageRig(t)
	code, body := postAdminLanguage(g, "owner-token", "fr")
	if code != 422 {
		t.Fatalf("POST = %d, want 422", code)
	}
	if !strings.Contains(body, `id="admin-language-choice"`) || !strings.Contains(body, `aria-describedby="hm-form-errors"`) {
		t.Errorf("fieldset is not described by the error summary:\n%s", body)
	}
	if strings.Contains(localesBody(t, g), `aria-describedby="hm-form-errors"`) {
		t.Error("described by an error summary that is not shown")
	}
}
