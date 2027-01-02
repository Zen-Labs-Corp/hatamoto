package admin

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/siteconfig"
)

// businessRig is an owner rig whose site has a default locale, a locale that
// does not inherit one field, one with no office and one with its own office.
// When pseudo is set the owner reads the admin in the pseudo pack.
func businessRig(t *testing.T, pseudo bool) (*ownerRig, *fakeSite) {
	t.Helper()
	g, site := localeRig(t, siteconfig.LocaleEntry{Tag: "en"}, siteconfig.LocaleEntry{Tag: "nl", Segment: "nl"},
		siteconfig.LocaleEntry{Tag: "fr", Segment: "fr"}, siteconfig.LocaleEntry{Tag: "es", Segment: "es"})
	site.cfg.BusinessProfile = []byte(`{"hours_note":"Mon to Fri","office":true,"sameas":["https://example.test/profile"]}`)
	site.cfg.LocaleProfiles = []byte(`{"nl":{"hours_note":"","no_inherit":["hours_note","amenity_presets.wifi"]},"fr":{"no_office":true},"es":{"address":{"street":"1 Example Street"}}}`)
	if pseudo {
		g.a.deps.AdminLanguages = shippedLanguages(t)
		g.owner.Language = ptr(i18ntest.PseudoTag)
	}
	return g, site
}

func TestBusinessTabFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	place := P("Settings") + " > " + P("General")
	const path, organisation = "/admin/settings/locales/business", "/admin/settings/locales/organisation"

	t.Run("multi page", func(t *testing.T) {
		t.Parallel()
		g, _ := businessRig(t, true)
		rec := g.do("GET", path, "owner-token", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		body := rec.Body.String()
		w := func(parts ...string) { t.Helper(); wantRaw(t, body, parts...) }
		w(`<title>`, escaped("Business details"), ` · `)
		w(`<nav class="hm-jumpnav" aria-label="`, P("Locales"), `">`)
		w(`id="organisation-address-card-title">`, escaped("Organisation address"), `</h2><p class="hm-muted">`,
			escaped("Which address the organisation prints on locale pages. Shared pages and single-language sites always use the default locale's address."), `</p>`)
		w(`<legend class="hm-field__label">`, escaped("Organisation address on locale pages"), `</legend>`)
		for _, choice := range []string{"The default locale's address on every page", "The locale's office; none without one", "The locale's office; the default locale's address without one"} {
			w(`<span>`, escaped(choice), `</span></label>`)
		}
		w(`<span>`, escaped("Save organisation address"), `</span></button>`)
		w(`id="locales-card-title">`, escaped("Business details"), `</h2><p class="hm-muted">`,
			escaped("Each locale is its own business. The default locale is also your organisation; other locales use its values for empty fields (grey text). Changing the Language in {place} swaps the roles: the old default's own details move to its card here, and the new default's card becomes the organisation.", i18n.A("place", place)), `</p>`)
		dot := `<span class="hm-badge__dot" aria-hidden="true"></span>`
		w(dot, escaped("Default"), `</span> <span class="hm-badge hm-badge--success">`, dot, escaped("Office"), `</span></summary>`)
		w(dot, escaped("Defaults"), `</span></summary>`)
		w(dot, escaped("No office"), `</span></summary>`)
		w(dot, escaped("Own office"), `</span></summary>`)
		for _, name := range []string{"English", "Dutch", "French", "Spanish"} {
			w(`aria-hidden="true">`, escaped("Save {name}", i18n.A("name", name)), `</button>`)
			w(`<span>`, escaped("Save {name}", i18n.A("name", name)), `</span></button>`)
		}
		w(`<p class="hm-muted">`, escaped("This is also your organisation."), `</p>`)
		// The Add button and its item word come from the same pack.
		w(escaped("Add {name}", i18n.A("name", P("founder"))), `</button>`)
	})

	t.Run("card fields", func(t *testing.T) {
		t.Parallel()
		g, _ := businessRig(t, true)
		body := g.do("GET", path, "owner-token", nil, nil).Body.String()
		_, nl, _ := strings.Cut(body, `id="locale-nl"`)
		nl, _, _ = strings.Cut(nl, `id="locale-fr"`)
		w := func(parts ...string) { t.Helper(); wantRaw(t, nl, parts...) }
		w(`<legend class="hm-field__label">`, escaped("Not inherited, empty"), `</legend>`)
		w(`placeholder="`, P("Not inherited, empty"), `"`)
		w(`id="sf-loc_nl-hours_note-help">`, escaped("Not inherited, empty."), `</p>`)
		// The field name in the switch label comes from the same pack.
		w(`<span>`, escaped("{field}: use the default locale's value", i18n.A("field", P("Hours note"))), `</span>`)
		w(`id="sf-loc_nl-business_type-help">`, escaped("Empty prints {type}.", i18n.A("type", "LocalBusiness")), `</p>`)
		w(`id="sf-loc_nl-vat_id-help">`, escaped("Empty uses the default locale's VAT ID."), `</p>`)
		w(`id="sf-loc_nl-name-help">`, escaped("Names this locale's local business and is printed as its legal name. Empty uses the site name."), `</p>`)
		w(`id="sf-loc_nl-founders-help">`, escaped("Empty uses the default locale's value."), `</p>`)
		w(`id="sf-loc_nl-accepts_reservations-help">`, escaped("{choice} uses the default locale's value.", i18n.A("choice", P("Not stated"))), `</p>`)
		_, fr, _ := strings.Cut(body, `id="locale-fr"`)
		wantRaw(t, fr, `id="sf-loc_fr-no_office-help">`, escaped("This locale prints the organisation only, no local business."), `</p>`)
	})

	t.Run("card errors", func(t *testing.T) {
		t.Parallel()
		g, _ := businessRig(t, true)
		rec := g.do("POST", path+"/en", "owner-token", url.Values{"loc_en.employees_min": {"ten"}}, nil)
		if rec.Code != 422 {
			t.Fatalf("status %d", rec.Code)
		}
		body := rec.Body.String()
		wantRaw(t, body, `<h2 class="hm-formerrors__title">`, escaped("There is a problem with this form"), `</h2>`)
		wantRaw(t, body, `: `, escaped("Enter a whole number"), `</a></li>`)
		wantRaw(t, body, `aria-hidden="true">`, escaped("Save {name}", i18n.A("name", "English")), `</button>`)
		// The summary words are the pack's; the rules of the business details
		// themselves stay English until the validation row.
		rec = g.do("POST", path+"/nl", "owner-token", url.Values{"loc_nl.rating.count": {"ten"}}, nil)
		wantRaw(t, rec.Body.String(), `">`, escaped("Rating")+" "+escaped("Count"), `: Enter a whole number of 1 or more.</a></li>`)
	})

	t.Run("single locale", func(t *testing.T) {
		t.Parallel()
		g := newOwnerRig(t, true)
		g.a.deps.AdminLanguages = shippedLanguages(t)
		g.owner.Language = ptr(i18ntest.PseudoTag)
		body := g.do("GET", path, "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `id="locales-card-title">`, escaped("Business details"), `</h2><p class="hm-muted">`,
			escaped("Each locale is its own business. The default locale is also your organisation; other locales use its values for empty fields (grey text)."), `</p>`)
		if strings.Contains(body, `id="organisation-address"`) {
			t.Error("a single-locale site shows the organisation address card")
		}
	})
}

func TestBusinessRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	const path, organisation = "/admin/settings/locales/business", "/admin/settings/locales/organisation"
	errPage := func(t *testing.T, rec *httptest.ResponseRecorder, status int, heading, msg string) {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("status %d, want %d", rec.Code, status)
		}
		body := rec.Body.String()
		atEsc(t, body, `<h1 class="hm-empty__title">`, heading, `</h1>`)
		atEsc(t, body, `</h1><p class="hm-muted">`, msg, `</p>`)
	}
	flash := func(t *testing.T, rec *httptest.ResponseRecorder, want string) {
		t.Helper()
		if rec.Code != 303 {
			t.Fatalf("status %d, want 303", rec.Code)
		}
		if kind, msg := startFlash(t, rec); kind != "success" || msg != want {
			t.Errorf("flash = %s %q, want success %q", kind, msg, want)
		}
	}

	t.Run("error pages", func(t *testing.T) {
		t.Parallel()
		g, site := businessRig(t, true)
		errPage(t, g.do("POST", path+"/nl?a=%zz", "owner-token", url.Values{}, nil), 400, "Bad request", "The form could not be read.")
		errPage(t, g.do("POST", path+"/xx", "owner-token", url.Values{}, nil), 404, "Not found", "That locale is not on your site.")

		rec := g.do("POST", organisation, "owner-token", url.Values{"org_address": {"bogus"}}, nil)
		if rec.Code != 422 {
			t.Fatalf("status %d", rec.Code)
		}
		atEsc(t, rec.Body.String(), `<p class="hm-field__error" id="org-address-error">`, "Choose one of the options.", `</p>`)

		g.a.deps.Site = updateFails{site}
		errPage(t, g.do("POST", path+"/en", "owner-token", url.Values{"loc_en.tax_id": {"TX-1"}}, nil), 500, "Something went wrong", "The business details could not be saved.")
		errPage(t, g.do("POST", organisation, "owner-token", url.Values{"org_address": {"locale"}}, nil), 500, "Something went wrong", "The setting could not be saved.")
	})

	t.Run("unreadable profile", func(t *testing.T) {
		t.Parallel()
		g, site := businessRig(t, true)
		site.cfg.BusinessProfile = []byte(`{"tax_id":"TX-1","employees_min":"ten"}`)
		errPage(t, g.do("POST", organisation, "owner-token", url.Values{"org_address": {"locale"}}, nil), 422, "Nothing was saved",
			"The stored business details cannot be read, so nothing was saved. Fix them on the default locale's card first.")
	})

	t.Run("flashes", func(t *testing.T) {
		t.Parallel()
		g, _ := businessRig(t, true)
		flash(t, g.do("POST", path+"/nl", "owner-token", url.Values{"loc_nl.phone": {"555 0122"}}, nil), i18n.Format(i18ntest.Pseudo("Saved {name}."), i18n.A("name", "Dutch")))
		flash(t, g.do("POST", organisation, "owner-token", url.Values{"org_address": {"locale"}}, nil), i18ntest.Pseudo("Organisation address saved."))
	})
}

func TestBusinessTabEnglish(t *testing.T) {
	t.Parallel()
	const path, organisation = "/admin/settings/locales/business", "/admin/settings/locales/organisation"

	t.Run("multi page", func(t *testing.T) {
		t.Parallel()
		g, _ := businessRig(t, false)
		body := g.do("GET", path, "owner-token", nil, nil).Body.String()
		for _, want := range []string{
			`<nav class="hm-jumpnav" aria-label="Locales">`,
			`id="organisation-address-card-title">Organisation address</h2><p class="hm-muted">Which address the organisation prints on locale pages. Shared pages and single-language sites always use the default locale&#39;s address.</p>`,
			`<legend class="hm-field__label">Organisation address on locale pages</legend>`,
			`<span>The locale&#39;s office; the default locale&#39;s address without one</span>`,
			`<span>Save organisation address</span></button>`,
			`Changing the Language in Settings &gt; General swaps the roles: the old default&#39;s own details move to its card here, and the new default&#39;s card becomes the organisation.</p>`,
			`aria-hidden="true">Save Dutch</button>`, `<span>Save Dutch</span></button>`,
			`<p class="hm-muted">This is also your organisation.</p>`,
			`<legend class="hm-field__label">Not inherited, empty</legend>`, `placeholder="Not inherited, empty"`,
			`id="sf-loc_nl-hours_note-help">Not inherited, empty.</p>`,
			`<span>Hours note: use the default locale&#39;s value</span>`,
			`id="sf-loc_nl-business_type-help">Empty prints LocalBusiness.</p>`,
			`id="sf-loc_nl-catalog_name-help">Empty uses the default locale&#39;s value, or &#34;Services&#34; when that is empty too.</p>`,
			`id="sf-loc_nl-accepts_reservations-help">Not stated uses the default locale&#39;s value.</p>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("English lost %q", want)
			}
		}
	})

	t.Run("replies", func(t *testing.T) {
		t.Parallel()
		g, _ := businessRig(t, false)
		rec := g.do("POST", organisation, "owner-token", url.Values{"org_address": {"bogus"}}, nil)
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), `<p class="hm-field__error" id="org-address-error">Choose one of the options.</p>`) {
			t.Errorf("org 422: %d", rec.Code)
		}
		if rec := g.do("POST", path+"/xx", "owner-token", url.Values{}, nil); rec.Code != 404 || !strings.Contains(rec.Body.String(), "That locale is not on your site.") {
			t.Errorf("404: %d", rec.Code)
		}
		if kind, msg := startFlash(t, g.do("POST", path+"/nl", "owner-token", url.Values{"loc_nl.phone": {"555 0122"}}, nil)); kind != "success" || msg != "Saved Dutch." {
			t.Errorf("flash = %s %q", kind, msg)
		}
	})
}
