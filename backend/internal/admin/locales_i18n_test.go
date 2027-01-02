package admin

import (
	"context"
	"fmt"
	"html/template"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/siteconfig"
)

// pseudoLocaleFixture is the locale fixture (English, hidden French, a visitor
// entry validator) for an owner who reads the admin in the pseudo pack.
func pseudoLocaleFixture(t *testing.T) (*ownerRig, *fakeSite) {
	t.Helper()
	g, site := entryRig(t)
	g.a.deps.AdminLanguages = shippedLanguages(t)
	g.owner.Language = ptr(i18ntest.PseudoTag)
	return g, site
}

// localeRow is the table row of tag in a Locales tab body.
func localeRow(t *testing.T, body, tag string) string {
	t.Helper()
	_, after, ok := strings.Cut(body, `<tr id="row-`+tag+`">`)
	if !ok {
		t.Fatalf("no row for %s", tag)
	}
	row, _, _ := strings.Cut(after, `</tr>`)
	return row
}

// fourLocales gives the fixture a default, a public locale with no office, a
// hidden one with its own office, and one on the defaults.
func fourLocales(site *fakeSite) {
	site.cfg.Locales = []siteconfig.LocaleEntry{{Tag: "en"}, {Tag: "fr", Segment: "fr", Countries: []string{"FR"}}, {Tag: "nl", Segment: "nl", Hidden: true}, {Tag: "es", Segment: "es"}}
	site.cfg.LocaleProfiles = []byte(`{"fr":{"no_office":true},"nl":{"address":{"street":"1 Example Street"}}}`)
}

func TestLocalesTabFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	t.Run("table and row menu", func(t *testing.T) {
		t.Parallel()
		g, site := pseudoLocaleFixture(t)
		fourLocales(site)
		site.cfg.XDefaultLocale = "en"
		rec := g.do("GET", "/admin/settings/locales", "owner-token", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		body := rec.Body.String()
		w := func(parts ...string) { wantRaw(t, body, parts...) }
		w(`<title>`, escaped("Locales"), ` · `)
		w(`<p class="hm-muted">`, escaped("The order below is the order of the language switcher and of hreflang links. Nothing is public until you switch it on."), `</p>`)
		w(`<caption class="hm-visually-hidden">`, escaped("Your locales"), `</caption>`)
		w(`<th scope="col" class="hm-col-title">`, escaped("Locale"), `</th><th scope="col">`, escaped("Address"), `</th><th scope="col">`, escaped("Visitors"), `</th><th scope="col">`, escaped("Countries"), `</th><th scope="col">`, escaped("Business details"), `</th>`)
		w(`<span>`, escaped("Add locale"), `</span>`)

		badge := func(row, english string) {
			t.Helper()
			if !strings.Contains(row, `</span>`+escaped(english)+`</span>`) {
				t.Errorf("row lacks badge %q:\n%s", english, row)
			}
		}
		en := localeRow(t, body, "en")
		badge(en, "Default, also for search engines")
		badge(en, "Public")
		badge(en, "Organisation")
		if !strings.Contains(en, `<span class="hm-table__sub">`+escaped("no prefix")+`</span>`) {
			t.Errorf("default row lacks the no prefix cell:\n%s", en)
		}
		if !strings.Contains(en, `role="menuitem">`+escaped("Move down")+`</button>`) || strings.Contains(en, escaped("Remove locale")) {
			t.Errorf("default row menu:\n%s", en)
		}

		fr := localeRow(t, body, "fr")
		badge(fr, "No office")
		badge(fr, "Public")
		for _, m := range []string{"Move up", "Move down", "Hide from visitors"} {
			if !strings.Contains(fr, `role="menuitem">`+escaped(m)+`</button>`) {
				t.Errorf("fr menu lacks %q", m)
			}
		}
		if !strings.Contains(fr, `<a role="menuitem" href="/admin/settings/locales/edit/fr">`+escaped("Edit")+`</a>`) {
			t.Error("fr menu lacks Edit")
		}
		if !strings.Contains(fr, `data-hm-confirm="`+escaped("Pages in {name} stop being reachable on your site. They are not deleted.", i18n.A("name", "French"))+`" data-hm-confirm-label="`+escaped("Remove locale")+`"`) {
			t.Errorf("fr menu lacks the pack warning:\n%s", fr)
		}
		if !strings.Contains(fr, `data-hm-danger>`+escaped("Remove")+`</a>`) {
			t.Error("fr menu lacks Remove")
		}

		de := localeRow(t, body, "nl")
		badge(de, "Hidden, not public yet")
		badge(de, "Own office")
		if !strings.Contains(de, `role="menuitem">`+escaped("Make public")+`</button>`) {
			t.Error("de menu lacks Make public")
		}
		badge(localeRow(t, body, "es"), "Defaults")

		for _, english := range []string{`>Hidden, not public yet</span>`, `>Own office</span>`, `<th scope="col">Address</th>`, `>Make public</button>`, `>Organisation</span>`} {
			if strings.Contains(body, english) {
				t.Errorf("English left under the pack: %q", english)
			}
		}
	})

	t.Run("search engine default", func(t *testing.T) {
		t.Parallel()
		g, site := pseudoLocaleFixture(t)
		fourLocales(site)
		site.cfg.XDefaultLocale = "es"
		body := g.do("GET", "/admin/settings/locales", "owner-token", nil, nil).Body.String()
		if en := localeRow(t, body, "en"); !strings.Contains(en, `</span>`+escaped("Default")+`</span>`) || strings.Contains(en, "search engines") {
			t.Errorf("default row:\n%s", en)
		}
		if es := localeRow(t, body, "es"); !strings.Contains(es, `</span>`+escaped("Search engine default")+`</span>`) {
			t.Errorf("x-default row:\n%s", es)
		}
	})

	t.Run("single locale", func(t *testing.T) {
		t.Parallel()
		g, site := pseudoLocaleFixture(t)
		site.cfg.Locales = nil
		body := g.do("GET", "/admin/settings/locales", "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `<caption class="hm-visually-hidden">`, escaped("Your locales"), `</caption>`)
		wantRaw(t, body, `<span class="hm-table__sub">`, escaped("no prefix"), `</span>`)
		wantRaw(t, body, `</span>`, escaped("Organisation"), `</span>`)
		if strings.Contains(body, `id="visitor-entry-form"`) {
			t.Error("a single-locale site shows the Visitor entry panel")
		}
	})

	t.Run("dialog", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoLocaleFixture(t)
		body := g.do("GET", "/admin/settings/locales", "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `id="add-locale-desc">`, escaped("Nothing is public until you switch it on."), `</p>`)
		wantRaw(t, body, `<button type="submit" class="hm-btn hm-btn--secondary"><span>`, escaped("Cancel"), `</span></button>`)
	})

	t.Run("convert callout", func(t *testing.T) {
		t.Parallel()
		g, site := pseudoLocaleFixture(t)
		site.cfg.Locales = nil
		g.a.deps.LocaleConvert, g.a.deps.LocaleConvertCandidates = &fakeConvert{}, func(context.Context) (bool, error) { return true, nil }
		body := g.do("GET", "/admin/settings/locales", "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `<p class="hm-callout__title">`, escaped("Moving from region page trees?"), `</p>`)
		wantRaw(t, body, `<p>`, escaped("If your site keeps each region in its own page tree, convert it once instead of creating the pages again. Addresses do not change."), `</p>`)
		wantRaw(t, body, `<span>`, escaped("Convert region pages"), `</span></a>`)

		en, enSite := entryRig(t)
		enSite.cfg.Locales = nil
		en.a.deps.LocaleConvert, en.a.deps.LocaleConvertCandidates = &fakeConvert{}, func(context.Context) (bool, error) { return true, nil }
		wantRaw(t, en.do("GET", "/admin/settings/locales", "owner-token", nil, nil).Body.String(), `<p class="hm-callout__title">Moving from region page trees?</p>`)
	})

	t.Run("language packs card", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoLocaleFixture(t)
		g.a.deps.Growth.LanguagePacks = &fakeLanguagePacks{packs: []LanguagePackInfo{{Name: "nl", Tag: "nl", Version: "1.2.0", Loaded: true}}}
		body := g.do("GET", "/admin/settings/locales", "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `id="language-packs-title">`, escaped("Language packs"), `</h2>`)
		wantRaw(t, body, `<p class="hm-muted">`, escaped("Core text of your public pages in another language. One pack per language."), `</p>`)
		wantRaw(t, body, `<span class="hm-muted hm-card__foot-note">`, escaped("Owner texts you edited still win over a pack. Packs are plain text. English is used for anything a pack does not cover."), `</span>`)
		wantRaw(t, body, `<span>`, escaped("Install a pack"), `</span></a>`)

		g, _ = pseudoLocaleFixture(t)
		g.a.deps.Growth.LanguagePacks = &fakeLanguagePacks{listErr: fmt.Errorf("boom")}
		body = g.do("GET", "/admin/settings/locales", "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `<p class="hm-callout__title">`, escaped("Not available"), `</p>`)
		wantRaw(t, body, `<span>`, escaped("Retry"), `</span></a>`)
	})

	t.Run("english", func(t *testing.T) {
		t.Parallel()
		g, site := entryRig(t)
		fourLocales(site)
		site.cfg.XDefaultLocale = "en"
		body := g.do("GET", "/admin/settings/locales", "owner-token", nil, nil).Body.String()
		for _, want := range []string{
			`<caption class="hm-visually-hidden">Your locales</caption>`,
			`<th scope="col" class="hm-col-title">Locale</th><th scope="col">Address</th><th scope="col">Visitors</th><th scope="col">Countries</th><th scope="col">Business details</th>`,
			`</span>Default, also for search engines</span>`,
			`<span class="hm-table__sub">no prefix</span>`,
			`</span>Hidden, not public yet</span>`,
			`</span>Organisation</span>`, `</span>No office</span>`, `</span>Own office</span>`, `</span>Defaults</span>`,
			`data-hm-confirm="Pages in French stop being reachable on your site. They are not deleted." data-hm-confirm-label="Remove locale"`,
			`<p class="hm-muted">Entry paths go to /&lt;locale&gt;&lt;path&gt;, for example /contact-form.</p>`,
			`<p class="hm-muted">Switcher link: /locale?l=&lt;segment&gt;&amp;to=&lt;path&gt;</p>`,
			`<p class="hm-muted">The order below is the order of the language switcher and of hreflang links. Nothing is public until you switch it on.</p>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("English lost %q", want)
			}
		}
		if strings.Contains(body, P("Locale")+`</th>`) {
			t.Error("pseudo text on the English page")
		}
	})
}

func TestVisitorEntryFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g, site := pseudoLocaleFixture(t)
	site.cfg.VisitorEntry = siteconfig.VisitorEntry{Enabled: true, Paths: []string{"/contact-form"}, LegacyCookie: "old_loc"}
	body := g.do("GET", "/admin/settings/locales", "owner-token", nil, nil).Body.String()
	w := func(parts ...string) { wantRaw(t, body, parts...) }
	w(`<button type="submit" class="hm-visually-hidden" tabindex="-1" aria-hidden="true">`, escaped("Save"), `</button>`)
	w(`id="visitor-entry-title">`, escaped("Visitor entry"), `</h2><p class="hm-muted">`, escaped("Send visitors who open your site's home page, or a path below, to the locale that suits them. Off by default: nothing changes until you turn it on."), `</p>`)
	w(`aria-describedby="entry-enabled-help"><span>`, escaped("Send visitors of / to their locale"), `</span>`)
	w(`id="entry-enabled-help">`, escaped("Saved choice, then country, then the default locale."), `</p>`)
	w(`aria-describedby="entry-keep-locale-help"><span>`, escaped("Keep visitors in their locale"), `</span>`)
	w(`id="entry-keep-locale-help">`, escaped("Adds the locale to links that point to other pages."), `</p>`)
	w(`<p class="hm-muted">`, escaped("Entry paths go to {pattern}, for example /contact-form.", i18n.A("pattern", "/<locale><path>")), `</p>`)
	w(`for="entry-path-0">`, escaped("Entry path {n}", i18n.A("n", "1")), `</label>`)
	w(`for="entry-path-1">`, escaped("Entry path {n}", i18n.A("n", "2")), `</label>`)
	w(`aria-label="`, escaped("Remove {path}", i18n.A("path", "/contact-form")), `"`)
	w(`<span>`, escaped("Remove"), `</span></button>`)
	w(`<span>`, escaped("Add path"), `</span></button>`)
	w(`for="entry-cookie">`, escaped("Old cookie name (optional)"), `</label>`)
	w(`id="entry-cookie-help">`, escaped("A cookie your previous site set, holding a locale address segment. It is read only when the visitor has no saved choice."), `</p>`)
	w(`<p class="hm-muted">`, escaped("Switcher link: {link}", i18n.A("link", "/locale?l=<segment>&to=<path>")), `</p>`)
	w(`<footer class="hm-card__foot"><button type="submit" class="hm-btn hm-btn--primary"><span>`, escaped("Save"), `</span></button>`)

	t.Run("add path", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoLocaleFixture(t)
		rec := g.do("POST", "/admin/settings/locales/entry", "owner-token", url.Values{"entry_path": {"/a", ""}, "add_entry_path": {"1"}}, nil)
		wantRaw(t, rec.Body.String(), `for="entry-path-2">`, escaped("Entry path {n}", i18n.A("n", "3")), `</label>`)
	})

	t.Run("summary labels", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoLocaleFixture(t)
		code, body := entryPost(g, "owner-token", url.Values{"entry_path": {"/bad"}, "enabled": {"true"}})
		if code != 422 {
			t.Fatalf("status %d", code)
		}
		wantRaw(t, body, `<li><a href="#entry-path-0">`, escaped("Entry paths"), `: `, template.HTMLEscapeString(`entry path "/bad" is a route of its own`), `</a></li>`)

		g.a.deps.ValidateVisitorEntry = func(context.Context, []siteconfig.LocaleEntry, string, bool, siteconfig.VisitorEntry) (siteconfig.VisitorEntry, error) {
			return siteconfig.VisitorEntry{}, fieldErr{"visitor_entry", "the old cookie name is not allowed"}
		}
		code, body = entryPost(g, "owner-token", url.Values{"legacy_cookie": {"x"}})
		if code != 422 {
			t.Fatalf("status %d", code)
		}
		wantRaw(t, body, `<li><a href="#entry-cookie">`, escaped("Old cookie name"), `: the old cookie name is not allowed</a></li>`)
	})

	t.Run("english", func(t *testing.T) {
		t.Parallel()
		g, _ := entryRig(t)
		code, body := entryPost(g, "owner-token", url.Values{"entry_path": {"/bad"}})
		if code != 422 {
			t.Fatalf("status %d", code)
		}
		wantRaw(t, body, `<li><a href="#entry-path-0">Entry paths: entry path &#34;/bad&#34; is a route of its own</a></li>`)
		wantRaw(t, body, `<label class="hm-field__label" for="entry-path-0">Entry path 1</label>`)
	})
}

func TestLocaleEditFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	fields := func(t *testing.T, body string, defaultLocale bool) {
		t.Helper()
		w := func(parts ...string) { wantRaw(t, body, parts...) }
		w(`for="locale-segment">`, escaped("Address prefix"), `</label>`)
		segHelp := "Lowercase letters, digits and hyphens. Empty uses the full code. Changing it moves every page of this locale to the new address."
		pubHelp := "Off: the address answers not found and the locale is left out of sitemaps and hreflang links."
		if defaultLocale {
			segHelp = "Lowercase letters, digits and hyphens. Empty keeps this locale at the root of the site. Changing it moves every page of this locale to the new address."
			pubHelp = "The default locale is always public."
		}
		w(`id="locale-segment-help">`, escaped(segHelp), `</p>`)
		w(`for="locale-name">`, escaped("Display name"), `</label>`)
		w(`id="locale-name-help">`, escaped("Shown in the admin. Themes can use it later."), `</p>`)
		w(`for="locale-countries">`, escaped("Countries"), `</label>`)
		w(`id="locale-countries-help">`, escaped("Two-letter country codes separated by commas, for example FR, DE. A country can belong to one locale."), `</p>`)
		w(`<span>`, escaped("Public"), `</span></label>`)
		w(`id="locale-public-help">`, escaped(pubHelp), `</p>`)
		w(`<span>`, escaped("Cancel"), `</span></a>`)
		w(`<button type="submit" class="hm-btn hm-btn--primary"><span>`, escaped("Save locale"), `</span></button>`)
	}

	for _, tc := range []struct {
		name, tag string
		def       bool
	}{{"other locale", "fr", false}, {"default locale", "en", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g, _ := pseudoLocaleFixture(t)
			rec := g.do("GET", "/admin/settings/locales/edit/"+tc.tag, "owner-token", nil, nil)
			if rec.Code != 200 {
				t.Fatalf("status %d", rec.Code)
			}
			fields(t, rec.Body.String(), tc.def)
		})
	}

	t.Run("summary labels", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoLocaleFixture(t)
		for _, tc := range []struct{ field, label, msg, anchor string }{
			{"locales", "Address prefix", "that prefix is taken", "locale-segment"},
			{"countries", "Countries", "unknown country ZZ", "locale-countries"},
			{"x_default_locale", "Public", "x-default is hidden", "locale-public"},
		} {
			g.a.deps.ValidateLocales = func(context.Context, string, []siteconfig.LocaleEntry, bool, string) ([]siteconfig.LocaleEntry, string, error) {
				return nil, "", fieldErr{tc.field, tc.msg}
			}
			rec := g.do("POST", "/admin/settings/locales/update/fr", "owner-token", url.Values{"segment": {"fr"}, "name": {"X"}, "public": {"true"}}, nil)
			if rec.Code != 422 {
				t.Fatalf("%s: status %d", tc.field, rec.Code)
			}
			wantRaw(t, rec.Body.String(), `<li><a href="#`+tc.anchor+`">`, escaped(tc.label), `: `+tc.msg+`</a></li>`)
		}
	})

	t.Run("english", func(t *testing.T) {
		t.Parallel()
		g, _ := entryRig(t)
		body := g.do("GET", "/admin/settings/locales/edit/en", "owner-token", nil, nil).Body.String()
		for _, want := range []string{
			`for="locale-segment">Address prefix</label>`,
			`id="locale-segment-help">Lowercase letters, digits and hyphens. Empty keeps this locale at the root of the site. Changing it moves every page of this locale to the new address.</p>`,
			`id="locale-public-help">The default locale is always public.</p>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("English lost %q", want)
			}
		}
		body = g.do("GET", "/admin/settings/locales/edit/fr", "owner-token", nil, nil).Body.String()
		if want := `id="locale-segment-help">Lowercase letters, digits and hyphens. Empty uses the full code. Changing it moves every page of this locale to the new address.</p>`; !strings.Contains(body, want) {
			t.Errorf("English lost %q", want)
		}
	})
}

func TestLocaleBadgeStaysEnglish(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	for name, tc := range map[string]struct {
		p           bizprofile.Profile
		label, kind string
	}{
		"no office":  {bizprofile.Profile{NoOffice: true}, "No office", "neutral"},
		"own office": {bizprofile.Profile{Address: bizprofile.Address{Street: "1 Example Street"}}, "Own office", "success"},
		"defaults":   {bizprofile.Profile{}, "Defaults", "neutral"},
	} {
		if label, kind := localeBadge(tc.p); label != tc.label || kind != tc.kind {
			t.Errorf("%s: localeBadge = %q, %q; want %q, %q", name, label, kind, tc.label, tc.kind)
		}
		if id, _ := localeBadgeID(tc.p); pl.T(id) != i18ntest.Pseudo(tc.label) {
			t.Errorf("%s: localeBadgeID under the pack = %q", name, pl.T(id))
		}
	}
}
