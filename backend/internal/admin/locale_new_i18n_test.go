package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// withStartSources gives the rig a copier and one entry, so the form offers Start with.
func withStartSources(g *rig) {
	g.a.deps.Content.Copier = newFakeCopier()
	ents := newFakeEntities()
	ents.ents[fid(12)] = &entity.Entity{ID: fid(12), Locale: "en", Name: "Other"}
	g.a.deps.Content.Entities = ents
}

func TestLocaleNewFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	// fields is the shared form: the /new page and the Locales tab dialog print it.
	fields := func(t *testing.T, body string) {
		t.Helper()
		w := func(parts ...string) { wantRaw(t, body, parts...) }
		w(`for="locale-tag">`, escaped("Language and region"), ` <span class="hm-field__req">`)
		w(`id="locale-tag-help">`, escaped("A language code like fr covers every region. Add a region, like fr-CA, for one country. Pick a suggestion or type your own."), `</p>`)
		w(`for="locale-segment">`, escaped("Address prefix"), `</label>`)
		w(`id="locale-segment-help">`, escaped("Lowercase letters, digits and hyphens, like fr. Empty uses the full code, like fr-ca for fr-CA."), `</p>`)
		w(`for="locale-name">`, escaped("Display name"), `</label>`)
		w(`id="locale-name-help">`, escaped("Shown in the admin. Themes can use it later."), `</p>`)
		w(`id="locale-public" name="public" value="true" aria-describedby="locale-public-help"><span>`, escaped("Public"), `</span></label>`)
		w(`id="locale-public-help">`, escaped("Off: the address answers not found and the locale is left out of sitemaps and hreflang links until you are ready."), `</p>`)
		w(`<legend class="hm-field__label">`, escaped("Start with"), `</legend>`)
		w(`id="locale-start-help">`, escaped("Draft copies of your home page and the pages in your header menu are made in the new language. Nothing is published."), `</p>`)
		w(`<span>`, escaped("Nothing"), `</span>`)
		w(`<span>`, escaped("Draft copies of the home page and header menu pages"), `</span>`)
	}

	t.Run("page", func(t *testing.T) {
		t.Parallel()
		g := pseudoRig(t)
		withStartSources(g)
		rec := g.do("GET", "/admin/settings/locales/new", "owner-token", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		body := rec.Body.String()
		w := func(parts ...string) { wantRaw(t, body, parts...) }
		w(`<title>`, escaped("Add a locale"), ` · `)
		w(`<li aria-current="page">`, escaped("Add a locale"), `</li>`)
		w(`id="add-locale-title">`, escaped("Add a locale"), `</h2><p class="hm-muted">`, escaped("Nothing is public until you switch it on."), `</p>`)
		fields(t, body)
		w(`<span>`, escaped("Cancel"), `</span></a>`)
		w(`<button type="submit" class="hm-btn hm-btn--primary"><span>`, escaped("Add locale"), `</span></button>`)
	})

	t.Run("dialog on the Locales tab", func(t *testing.T) {
		t.Parallel()
		g := pseudoRig(t)
		withStartSources(g)
		rec := g.do("GET", "/admin/settings/locales", "owner-token", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		fields(t, rec.Body.String())
	})

	t.Run("english", func(t *testing.T) {
		t.Parallel()
		g := newRig(t)
		withStartSources(g)
		for _, path := range []string{"/admin/settings/locales/new", "/admin/settings/locales"} {
			rec := g.do("GET", path, "owner-token", nil, nil)
			body := rec.Body.String()
			if rec.Code != 200 || !strings.Contains(body, `for="locale-tag">Language and region <span`) || !strings.Contains(body, `<legend class="hm-field__label">Start with</legend>`) {
				t.Errorf("%s: %d, English form lost its text", path, rec.Code)
			}
			if strings.Contains(body, P("Language and region")) {
				t.Errorf("%s: pseudo text on the English page", path)
			}
		}
		body := g.do("GET", "/admin/settings/locales/new", "owner-token", nil, nil).Body.String()
		for _, want := range []string{"<title>Add a locale · ", "Nothing is public until you switch it on.", "<span>Add locale</span>", "<span>Cancel</span>"} {
			if !strings.Contains(body, want) {
				t.Errorf("missing %q", want)
			}
		}
	})
}
