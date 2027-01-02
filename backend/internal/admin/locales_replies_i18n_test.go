package admin

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/siteconfig"
)

// updateFails is a site store whose writes fail, for the 500 replies.
type updateFails struct{ SiteStore }

func (updateFails) Update(context.Context, siteconfig.UpdateInput) (*siteconfig.Config, error) {
	return nil, errors.New("db down")
}

// copiesRig is a two-locale site whose start sources are the home page and,
// through the header menu, About and Team; the errors make a source fail.
func copiesRig(g *ownerRig, site *fakeSite, errs map[int]error) {
	site.cfg.Locales = []siteconfig.LocaleEntry{{Tag: "en"}, {Tag: "fr", Segment: "fr"}}
	site.cfg.HomepageEntityID = fid(11)
	cp := newFakeCopier()
	g.a.deps.Content.Copier = cp
	g.a.deps.Content.Groups = newFakeGroups()
	ents := newFakeEntities()
	g.a.deps.Content.Entities = ents
	for i, name := range map[int]string{11: "Home", 12: "About", 13: "Team"} {
		ents.ents[fid(i)] = &entity.Entity{ID: fid(i), Locale: "en", Name: name}
	}
	g.a.deps.Growth.Menus = copiesMenus()
	for i, err := range errs {
		cp.errFor[fid(i)] = err
	}
}

func copiesMenus() *fakeMenus {
	ms := newFakeMenus()
	about, team := fid(12), fid(13)
	ms.add("Main", menu.LocationHeader, &menu.MenuItem{Label: "About", EntityID: &about, Children: []*menu.MenuItem{{Label: "Team", EntityID: &team}}})
	return ms
}

// postLocales posts kv to a Locales route and returns the response.
func postLocales(g *ownerRig, path string, kv url.Values) *httptest.ResponseRecorder {
	return g.do("POST", "/admin/settings/locales"+path, "owner-token", kv, nil)
}

func TestLocaleRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	place := P("Settings") + " > " + P("General")

	errPage := func(t *testing.T, rec *httptest.ResponseRecorder, status int, heading, msg string, args ...i18n.Arg) {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("status %d, want %d", rec.Code, status)
		}
		body := rec.Body.String()
		atEsc(t, body, `<h1 class="hm-empty__title">`, heading, `</h1>`)
		atEsc(t, body, `</h1><p class="hm-muted">`, msg, `</p>`, args...)
	}
	flash := func(t *testing.T, rec *httptest.ResponseRecorder, wantKind, want string) {
		t.Helper()
		if rec.Code != 303 {
			t.Fatalf("status %d, want 303", rec.Code)
		}
		if kind, msg := startFlash(t, rec); kind != wantKind || msg != want {
			t.Errorf("flash = %s %q, want %s %q", kind, msg, wantKind, want)
		}
	}

	t.Run("add field errors", func(t *testing.T) {
		t.Parallel()
		g, site := pseudoLocaleFixture(t)
		summary := func(kv url.Values, anchor, label, english string, args ...i18n.Arg) {
			t.Helper()
			rec := postLocales(g, "/add", kv)
			if rec.Code != 422 {
				t.Fatalf("status %d", rec.Code)
			}
			wantRaw(t, rec.Body.String(), `<li><a href="#`+anchor+`">`, escaped(label), `: `, escaped(english, args...), `</a></li>`)
		}
		summary(url.Values{"tag": {"!!"}}, "locale-tag", "Language and region", "Enter a language code like fr, or a language and region like fr-FR.")
		summary(url.Values{"tag": {"fr"}}, "locale-tag", "Language and region", "That locale is already on your site.")
		summary(url.Values{"tag": {"it"}, "name": {strings.Repeat("é", 81)}}, "locale-name", "Display name", "Use at most 80 characters.")
		site.cfg.Locales, site.cfg.Language = nil, ""
		summary(url.Values{"tag": {"it"}}, "locale-tag", "Language and region", "Set the site language in {place} first.", i18n.A("place", place))
	})

	t.Run("error pages", func(t *testing.T) {
		t.Parallel()
		g, site := pseudoLocaleFixture(t)
		errPage(t, g.do("GET", "/admin/settings/locales/edit/xx", "owner-token", nil, nil), 404, "Not found", "That locale is not on your site.")
		errPage(t, postLocales(g, "/order", url.Values{"order": {"en,xx"}}), 422, "Not saved", "The order must list each of your locales once. Reload the page and try again.")
		errPage(t, g.do("POST", "/admin/settings/locales/update/fr?a=%zz", "owner-token", url.Values{"public": {"true"}}, nil), 400, "Bad request", "The form could not be read.")
		errPage(t, postLocales(g, "/remove/en", url.Values{}), 422, "Not removed", "The default locale is your site language and cannot be removed. Change the site language in {place} first.", i18n.A("place", place))
		site.cfg.Locales[1].Hidden, site.cfg.XDefaultLocale = false, "fr"
		errPage(t, postLocales(g, "/remove/fr", url.Values{}), 422, "Not removed", "{name} is the default for search engines. Pick another one in {place} first.", i18n.A("name", "French"), i18n.A("place", P("Addresses and search engines")))
		g.a.deps.ValidateLocales = func(context.Context, string, []siteconfig.LocaleEntry, bool, string) ([]siteconfig.LocaleEntry, string, error) {
			return nil, "", fieldErr{"locales", "default must be first"}
		}
		rec := postLocales(g, "/order", url.Values{"order": {"fr,en"}})
		if rec.Code != 422 {
			t.Fatalf("status %d", rec.Code)
		}
		wantRaw(t, rec.Body.String(), `<h1 class="hm-empty__title">`, escaped("Not saved"), `</h1><p class="hm-muted">default must be first</p>`)
		site.cfg.Locales = nil
		errPage(t, postLocales(g, "/entry", url.Values{"enabled": {"true"}}), 422, "Not saved", "Add a second locale first: visitor entry applies to sites with two or more locales.")
	})

	t.Run("server errors", func(t *testing.T) {
		t.Parallel()
		g, site := pseudoLocaleFixture(t)
		g.a.deps.Site = updateFails{site}
		errPage(t, postLocales(g, "/add", url.Values{"tag": {"it"}}), 500, "Something went wrong", "The locale could not be added.")
		errPage(t, postLocales(g, "/order", url.Values{"order": {"fr,en"}}), 500, "Something went wrong", "The locales could not be saved.")
		errPage(t, postLocales(g, "/update/fr", url.Values{"public": {"true"}}), 500, "Something went wrong", "The locale could not be saved.")
		errPage(t, postLocales(g, "/entry", url.Values{"enabled": {"true"}}), 500, "Something went wrong", "The visitor entry settings could not be saved.")
	})

	t.Run("remove confirm", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoLocaleFixture(t)
		rec := g.do("GET", "/admin/settings/locales/remove/fr", "owner-token", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		body := rec.Body.String()
		atEsc(t, body, `<h1>`, "Remove {name}?", `</h1>`, i18n.A("name", "French"))
		atEsc(t, body, `<div class="hm-card__body"><p>`, "Pages in {name} stop being reachable on your site. They are not deleted.", `</p>`, i18n.A("name", "French"))
		atEsc(t, body, `<button type="submit" class="hm-btn hm-btn--danger"><span>`, "Remove locale", `</span></button>`)
	})

	t.Run("flashes", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoLocaleFixture(t)
		flash(t, postLocales(g, "/update/fr", url.Values{"public": {"true"}}), "success", pl.T("admin.locales.saved", i18n.A("name", "French")))
		flash(t, postLocales(g, "/order", url.Values{"order": {"fr,en"}}), "success", pl.T("admin.locales.order_saved"))
		flash(t, postLocales(g, "/order", url.Values{"order": {"fr,en"}, "moved": {"fr"}, "dir": {"up"}}), "success", pl.T("admin.locales.moved_up", i18n.A("name", "French")))
		flash(t, postLocales(g, "/order", url.Values{"order": {"fr,en"}, "moved": {"en"}, "dir": {"down"}}), "success", pl.T("admin.locales.moved_down", i18n.A("name", "English")))
		flash(t, postLocales(g, "/entry", url.Values{"enabled": {"true"}}), "success", pl.T("admin.locales.entry_saved"))
		flash(t, postLocales(g, "/remove/fr", url.Values{}), "success", pl.T("admin.locales.removed", i18n.A("name", "French")))
		flash(t, postLocales(g, "/add", url.Values{"tag": {"it-IT"}, "public": {"true"}}), "success", pl.T("admin.locales.added", i18n.A("name", "Italian (Italy)")))
		// The reason is the validator's English text, inside the pack sentence.
		g.a.deps.ValidateLocales = func(context.Context, string, []siteconfig.LocaleEntry, bool, string) ([]siteconfig.LocaleEntry, string, error) {
			return nil, "", fieldErr{"locales", "cannot publish"}
		}
		flash(t, postLocales(g, "/update/it-IT", url.Values{"public": {"true"}}), "error", pl.T("admin.locales.not_saved_reason", i18n.A("reason", "cannot publish"))+".")
	})

	t.Run("start with copies", func(t *testing.T) {
		t.Parallel()
		added := pl.T("admin.locales.added", i18n.A("name", "Italian (Italy)"))
		counts := func(n, skipped, failed int) []i18n.Arg {
			return []i18n.Arg{i18n.A("n", strconv.Itoa(n)), i18n.A("skipped", strconv.Itoa(skipped)), i18n.A("failed", strconv.Itoa(failed))}
		}
		for _, tc := range []struct {
			name     string
			errs     map[int]error
			homeOnly bool
			kind     string
			want     string
		}{
			{"created", nil, true, "success", pl.Plural("admin.locales.start_created", 1, counts(1, 0, 0)...)},
			{"created and skipped", map[int]error{13: entity.ErrLocaleTaken}, false, "success", pl.Plural("admin.locales.start_created_skipped", 2, counts(2, 1, 0)...)},
			{"created, skipped and failed", map[int]error{13: entity.ErrLocaleTaken, 12: errors.New("boom")}, false, "warning", pl.Plural("admin.locales.start_created_skipped_failed", 1, counts(1, 1, 1)...)},
			{"failed", map[int]error{11: errors.New("boom")}, true, "error", pl.Plural("admin.locales.start_created_failed", 0, counts(0, 0, 1)...)},
			{"all taken", map[int]error{11: entity.ErrLocaleTaken}, true, "warning", nothingCopied(pl, 1, 0, "it-IT", msgEntitiesCopyNoneOne)},
		} {
			g, site := pseudoLocaleFixture(t)
			copiesRig(g, site, tc.errs)
			if tc.homeOnly {
				g.a.deps.Growth.Menus = newFakeMenus()
			}
			rec := postLocales(g, "/add", url.Values{"tag": {"it-IT"}, "start": {"copies"}})
			if rec.Code != 303 {
				t.Fatalf("%s: status %d", tc.name, rec.Code)
			}
			if kind, msg := startFlash(t, rec); kind != tc.kind || msg != added+" "+tc.want {
				t.Errorf("%s: flash = %s %q, want %s %q", tc.name, kind, msg, tc.kind, added+" "+tc.want)
			}
		}
		// The two sentences that say nothing was made.
		g, site := pseudoLocaleFixture(t)
		copiesRig(g, site, nil)
		site.cfg.HomepageEntityID = fid(0)
		g.a.deps.Growth.Menus = newFakeMenus()
		if _, msg := startFlash(t, postLocales(g, "/add", url.Values{"tag": {"it-IT"}, "start": {"copies"}})); msg != added+" "+pl.T("admin.locales.start_nothing") {
			t.Errorf("flash = %q", msg)
		}
		g, site = pseudoLocaleFixture(t)
		site.cfg.Locales = nil
		g.a.deps.Content.Copier = newFakeCopier()
		r := httptest.NewRequest("POST", "/admin/settings/locales/add", nil)
		r = r.WithContext(context.WithValue(r.Context(), userKey, &CurrentUser{Language: i18ntest.PseudoTag}))
		if msg, kind := g.a.startWithCopies(r, "it-IT"); kind != "warning" || msg != pl.T("admin.locales.start_no_second") {
			t.Errorf("startWithCopies = %q %s", msg, kind)
		}
	})
}

func TestLocaleRepliesEnglish(t *testing.T) {
	t.Parallel()
	english := func(t *testing.T, rec *httptest.ResponseRecorder, wantKind, want string) {
		t.Helper()
		if kind, msg := startFlash(t, rec); rec.Code != 303 || kind != wantKind || msg != want {
			t.Errorf("%d flash = %s %q, want %s %q", rec.Code, kind, msg, wantKind, want)
		}
	}
	g, _ := entryRig(t)
	english(t, postLocales(g, "/update/fr", url.Values{"public": {"true"}}), "success", "Saved French.")
	english(t, postLocales(g, "/order", url.Values{"order": {"fr,en"}}), "success", "Locale order saved.")
	english(t, postLocales(g, "/order", url.Values{"order": {"fr,en"}, "moved": {"fr"}, "dir": {"up"}}), "success", "Moved French up.")
	english(t, postLocales(g, "/order", url.Values{"order": {"fr,en"}, "moved": {"en"}, "dir": {"down"}}), "success", "Moved English down.")
	english(t, postLocales(g, "/entry", url.Values{"enabled": {"true"}}), "success", "Visitor entry saved.")
	english(t, postLocales(g, "/remove/fr", url.Values{}), "success", "Removed French.")
	english(t, postLocales(g, "/add", url.Values{"tag": {"it-IT"}}), "success", "Added Italian (Italy).")

	rec := postLocales(g, "/add", url.Values{"tag": {"!!"}})
	wantRaw(t, rec.Body.String(), `<li><a href="#locale-tag">Language and region: Enter a language code like fr, or a language and region like fr-FR.</a></li>`)

	g, site := entryRig(t)
	site.cfg.Locales, site.cfg.Language = nil, ""
	rec = postLocales(g, "/add", url.Values{"tag": {"it"}})
	wantRaw(t, rec.Body.String(), `Set the site language in Settings &gt; General first.`)

	g, _ = entryRig(t)
	rec = postLocales(g, "/remove/en", url.Values{})
	wantRaw(t, rec.Body.String(), `<h1 class="hm-empty__title">Not removed</h1><p class="hm-muted">The default locale is your site language and cannot be removed. Change the site language in Settings &gt; General first.</p>`)
	confirm := g.do("GET", "/admin/settings/locales/remove/fr", "owner-token", nil, nil).Body.String()
	wantRaw(t, confirm, `<h1>Remove French?</h1>`)
	wantRaw(t, confirm, `<p>Pages in French stop being reachable on your site. They are not deleted.</p>`)

	for _, tc := range []struct {
		name string
		errs map[int]error
		home bool
		kind string
		want string
	}{
		{"one", nil, true, "success", "Added Italian (Italy). 1 draft copy created."},
		{"two, one skipped", map[int]error{13: entity.ErrLocaleTaken}, false, "success", "Added Italian (Italy). 2 draft copies created, 1 skipped."},
		{"none, one failed", map[int]error{11: errors.New("boom")}, true, "error", "Added Italian (Italy). 0 draft copies created, 1 failed."},
		{"one, one skipped, one failed", map[int]error{13: entity.ErrLocaleTaken, 12: errors.New("boom")}, false, "warning", "Added Italian (Italy). 1 draft copy created, 1 skipped, 1 failed."},
	} {
		g, site := entryRig(t)
		copiesRig(g, site, tc.errs)
		if tc.home {
			g.a.deps.Growth.Menus = newFakeMenus()
		}
		english(t, postLocales(g, "/add", url.Values{"tag": {"it-IT"}, "start": {"copies"}}), tc.kind, tc.want)
	}
}
