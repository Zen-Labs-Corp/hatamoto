package admin

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/siteconfig"
)

const addressesPath = "/admin/settings/locales/addresses"

// addressesRig is the locale fixture with a public French, for an owner who
// reads the admin in the pseudo pack when pseudo is set.
func addressesRig(t *testing.T, pseudo bool) (*ownerRig, *fakeSite) {
	t.Helper()
	g, site := localeFixture(t)
	site.cfg.Locales[1].Hidden = false
	if pseudo {
		g.a.deps.AdminLanguages = shippedLanguages(t)
		g.owner.Language = ptr(i18ntest.PseudoTag)
	}
	return g, site
}

func TestAddressesTabFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	place := P("Settings") + " > " + P("General")

	t.Run("form", func(t *testing.T) {
		t.Parallel()
		g, _ := addressesRig(t, true)
		rec := g.do("GET", addressesPath, "owner-token", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		body := rec.Body.String()
		w := func(parts ...string) { t.Helper(); wantRaw(t, body, parts...) }
		w(`<title>`, escaped("Addresses and search engines"), ` · `)
		w(`id="addresses-card-title">`, escaped("Addresses and search engines"), `</h2><p class="hm-muted">`,
			escaped("How each locale is addressed, and what search engines show visitors who match none."), `</p>`)
		w(`<label class="hm-field__label" for="default-locale">`, escaped("Default locale"), `</label>`)
		w(`id="default-locale-help">`, escaped("The site language, set in {place}. It is always public.", i18n.A("place", place)), `</p>`)
		w(`<span>`, escaped("Give the default locale its own address prefix too"), `</span>`)
		w(`id="prefix_all-help">`, escaped("Off keeps the default locale at the root of the site."), `</p>`)
		w(`<label class="hm-field__label" for="locale-xdefault">`, escaped("Default for search engines"), `</label>`)
		w(`<option value="" selected>`, escaped("Automatic"), `</option>`)
		w(`id="locale-xdefault-help">`, escaped("Shown to visitors who match no language. Automatic picks from the available translations. Hidden locales are not offered."), `</p>`)
		w(`<label class="hm-field__label" for="locale-sitemap_naming">`, escaped("Sitemap file names"), `</label>`)
		w(`<option value="group" selected>`, escaped("Group (sitemap-fr-blog.xml)"), `</option>`)
		w(`<option value="legacy">`, escaped("Legacy (sitemap-fr.xml)"), `</option>`)
		w(`id="locale-sitemap_naming-help">`, escaped("Group: one file per locale and group. Legacy: the file names the site used before locales. Old names redirect to the index."), `</p>`)
		w(`<span>`, escaped("Save"), `</span></button>`)
		// Locale names are data.
		w(`<option value="fr">French (fr)</option>`)
	})

	t.Run("single locale", func(t *testing.T) {
		t.Parallel()
		g, site := addressesRig(t, true)
		site.cfg.Locales = nil
		body := g.do("GET", addressesPath, "owner-token", nil, nil).Body.String()
		w := func(parts ...string) { t.Helper(); wantRaw(t, body, parts...) }
		w(`<p class="hm-empty__title">`, escaped("Add a second locale first"), `</p><p class="hm-muted">`,
			escaped("Address prefixes and the search engine default apply once your site has two or more locales."), `</p>`)
		w(`href="/admin/settings/locales/new"><span>`, escaped("Add a locale"), `</span></a>`)
	})

	t.Run("replies", func(t *testing.T) {
		t.Parallel()
		g, site := addressesRig(t, true)
		summary := func(kv url.Values, anchor, label, english string, args ...i18n.Arg) {
			t.Helper()
			rec := g.do("POST", addressesPath, "owner-token", kv, nil)
			if rec.Code != 422 {
				t.Fatalf("status %d", rec.Code)
			}
			wantRaw(t, rec.Body.String(), `<li><a href="#`+anchor+`">`, escaped(label), `: `, escaped(english, args...), `</a></li>`)
		}
		summary(url.Values{"sitemap_naming": {"bogus"}}, "locale-sitemap_naming", "Sitemap file names", "Choose Group or Legacy")

		// The clash message holds the quoted segment and the file name.
		site.cfg.Locales[1].Segment = "index"
		summary(url.Values{"sitemap_naming": {"legacy"}}, "locale-sitemap_naming", "Sitemap file names",
			"The locale segment {segment} is also a sitemap file name ({file}). Rename that segment first, or keep Group",
			i18n.A("segment", `"index"`), i18n.A("file", "sitemap-index.xml"))

		// A validator's own message is data: only its label follows the pack.
		g.a.deps.ValidateLocales = func(context.Context, string, []siteconfig.LocaleEntry, bool, string) ([]siteconfig.LocaleEntry, string, error) {
			return nil, "", fieldErr{"locales", "default must be first"}
		}
		rec := g.do("POST", addressesPath, "owner-token", url.Values{"prefix_all": {"true"}}, nil)
		wantRaw(t, rec.Body.String(), `<li><a href="#locale-locales">`, escaped("Address prefix"), `: default must be first</a></li>`)
		g.a.deps.ValidateLocales = func(context.Context, string, []siteconfig.LocaleEntry, bool, string) ([]siteconfig.LocaleEntry, string, error) {
			return nil, "", fieldErr{"x_default_locale", "not a locale"}
		}
		rec = g.do("POST", addressesPath, "owner-token", url.Values{"prefix_all": {"true"}}, nil)
		wantRaw(t, rec.Body.String(), `<li><a href="#locale-xdefault">`, escaped("Default for search engines"), `: not a locale</a></li>`)

		site.cfg.Locales = site.cfg.Locales[:1]
		rec = g.do("POST", addressesPath, "owner-token", url.Values{"prefix_all": {"true"}}, nil)
		if rec.Code != 422 {
			t.Fatalf("single: status %d", rec.Code)
		}
		atEsc(t, rec.Body.String(), `<h1 class="hm-empty__title">`, "Not saved", `</h1>`)
		atEsc(t, rec.Body.String(), `</h1><p class="hm-muted">`, "Add a second locale first: these settings apply to sites with two or more locales.", `</p>`)
	})

	t.Run("saved and failed", func(t *testing.T) {
		t.Parallel()
		g, site := addressesRig(t, true)
		rec := g.do("POST", addressesPath, "owner-token", url.Values{"prefix_all": {"true"}}, nil)
		if rec.Code != 303 {
			t.Fatalf("status %d", rec.Code)
		}
		if kind, msg := startFlash(t, rec); kind != "success" || msg != P("Address settings saved.") {
			t.Errorf("flash = %s %q", kind, msg)
		}
		g.a.deps.Site = updateFails{site}
		rec = g.do("POST", addressesPath, "owner-token", url.Values{"prefix_all": {"false"}}, nil)
		if rec.Code != 500 {
			t.Fatalf("status %d", rec.Code)
		}
		atEsc(t, rec.Body.String(), `</h1><p class="hm-muted">`, "The settings could not be saved.", `</p>`)
	})

	t.Run("remove names the tab", func(t *testing.T) {
		t.Parallel()
		g, site := addressesRig(t, true)
		site.cfg.XDefaultLocale = "fr"
		rec := g.do("POST", "/admin/settings/locales/remove/fr", "owner-token", url.Values{}, nil)
		if rec.Code != 422 {
			t.Fatalf("status %d", rec.Code)
		}
		atEsc(t, rec.Body.String(), `</h1><p class="hm-muted">`, "{name} is the default for search engines. Pick another one in {place} first.",
			`</p>`, i18n.A("name", "French"), i18n.A("place", P("Addresses and search engines")))
	})
}

func TestAddressesTabEnglish(t *testing.T) {
	t.Parallel()

	t.Run("form", func(t *testing.T) {
		t.Parallel()
		g, _ := addressesRig(t, false)
		body := g.do("GET", addressesPath, "owner-token", nil, nil).Body.String()
		for _, want := range []string{
			`id="addresses-card-title">Addresses and search engines</h2><p class="hm-muted">How each locale is addressed, and what search engines show visitors who match none.</p>`,
			`id="default-locale-help">The site language, set in Settings &gt; General. It is always public.</p>`,
			`<span>Give the default locale its own address prefix too</span>`,
			`<label class="hm-field__label" for="locale-xdefault">Default for search engines</label>`,
			`<option value="" selected>Automatic</option>`,
			`<option value="group" selected>Group (sitemap-fr-blog.xml)</option>`,
			`<option value="legacy">Legacy (sitemap-fr.xml)</option>`,
			`<label class="hm-field__label" for="locale-sitemap_naming">Sitemap file names</label>`,
			`<span>Save</span></button>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("English lost %q", want)
			}
		}
	})

	t.Run("replies", func(t *testing.T) {
		t.Parallel()
		g, site := addressesRig(t, false)
		site.cfg.Locales[1].Segment = "index"
		rec := g.do("POST", addressesPath, "owner-token", url.Values{"sitemap_naming": {"legacy"}}, nil)
		if want := `Sitemap file names: The locale segment &#34;index&#34; is also a sitemap file name (sitemap-index.xml). Rename that segment first, or keep Group</a></li>`; rec.Code != 422 || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("English clash lost %q (status %d)", want, rec.Code)
		}
		site.cfg.Locales[1].Segment = "fr"
		site.cfg.XDefaultLocale = "fr"
		rec = g.do("POST", "/admin/settings/locales/remove/fr", "owner-token", url.Values{}, nil)
		if want := "French is the default for search engines. Pick another one in Addresses and search engines first."; rec.Code != 422 || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("English refusal lost %q (status %d)", want, rec.Code)
		}
		rec = g.do("POST", addressesPath, "owner-token", url.Values{"sitemap_naming": {"bogus"}}, nil)
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), `Sitemap file names: Choose Group or Legacy</a></li>`) {
			t.Errorf("English naming error: status %d", rec.Code)
		}
		rec = g.do("POST", addressesPath, "owner-token", url.Values{"prefix_all": {"true"}}, nil)
		if kind, msg := startFlash(t, rec); kind != "success" || msg != "Address settings saved." {
			t.Errorf("flash = %s %q", kind, msg)
		}
	})
}
