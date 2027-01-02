package admin

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/i18n/i18ntest"

	"github.com/google/uuid"
)

// areaChromeRig is a rig whose owner reads the pseudo pack (or English) on the
// SEO, API keys and Menus pages.
func areaChromeRig(t *testing.T, pseudo bool) *rig {
	t.Helper()
	c := newSEORig(t, newFakeSEO())
	c.a.deps.Growth.Menus = newFakeMenus()
	c.a.deps.Growth.Pickers = fakePickers{}
	c.a.deps.APIKeys = &fakeKeys{keys: map[uuid.UUID]*auth.APIKey{}}
	if pseudo {
		c.a.deps.AdminLanguages = shippedLanguages(t)
		c.owner.Language = ptr(i18ntest.PseudoTag)
	}
	return c.rig
}

func getArea(t *testing.T, g *rig, path string) string {
	t.Helper()
	rec := g.do("GET", path, "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET %s = %d", path, rec.Code)
	}
	return rec.Body.String()
}

func TestAreaRegistryEnglishMatchesCatalog(t *testing.T) {
	en := adminEnglish()
	secs, tabs := map[string]bool{}, map[string]bool{}
	for _, ar := range []*adminArea{settingsArea, themeArea} {
		for _, sd := range ar.Registry {
			if secs[sd.ID] {
				t.Errorf("section %s is in two areas", sd.ID)
			}
			secs[sd.ID] = true
			tx, ok := areaSectionText[sd.ID]
			if !ok {
				t.Errorf("section %s has no ids", sd.ID)
				continue
			}
			if en.T(tx.label) != sd.Label || en.T(tx.desc) != sd.Desc {
				t.Errorf("section %s: catalog %q / %q, registry %q / %q", sd.ID, en.T(tx.label), en.T(tx.desc), sd.Label, sd.Desc)
			}
			if sd.Group != "" && areaGroupText[sd.Group] == "" {
				t.Errorf("group %q has no id", sd.Group)
			}
			for _, td := range sd.Tabs {
				if tabs[td.ID] {
					t.Errorf("tab %s is in two areas", td.ID)
				}
				tabs[td.ID] = true
				if id := areaTabText[td.ID]; id != "" {
					if en.T(id) != td.Label {
						t.Errorf("tab %s: catalog %q, registry %q", td.ID, en.T(id), td.Label)
					}
				} else if td.Label != sd.Label {
					t.Errorf("tab %s (%q) has no id and differs from its section %q", td.ID, td.Label, sd.Label)
				}
			}
		}
	}
	for g, id := range areaGroupText {
		if en.T(id) != g {
			t.Errorf("group %q: catalog %q", g, en.T(id))
		}
	}
	for _, ar := range adminAreas {
		if ar.labelID == "" || en.T(ar.labelID) != ar.Label {
			t.Errorf("area %s: label id %q", ar.ID, ar.labelID)
		}
	}
}

func TestLocalizeAreaNav(t *testing.T) {
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	secs := []SettingsSection{
		{ID: "locales", Label: "Locales", Desc: "Languages, addresses, search engines and business details.", Group: "Site", Tabs: []SettingsTab{
			{ID: "locales", Label: "Locales"}, {ID: "locale-texts", Label: "Language texts"},
		}},
		{ID: "module-x", Label: "Example", Desc: "A module page.", Group: "System", Tabs: []SettingsTab{{ID: "module-x", Label: "Example"}}},
	}
	localizeAreaNav(secs, pl)
	core := secs[0]
	if core.Label != P("Locales") || core.Desc != P("Languages, addresses, search engines and business details.") || core.Group != P("Site") {
		t.Errorf("core section = %+v", core)
	}
	if core.Tabs[0].Label != P("Locales") || core.Tabs[1].Label != P("Language texts") {
		t.Errorf("core tabs = %+v", core.Tabs)
	}
	mod := secs[1]
	if mod.Label != "Example" || mod.Desc != "A module page." || mod.Group != P("System") || mod.Tabs[0].Label != "Example" {
		t.Errorf("module section = %+v", mod)
	}
}

func TestLocalizeAreaCrumbs(t *testing.T) {
	P := i18ntest.Pseudo
	in := areaCrumbsFor("/admin", "api", Crumb{Label: "New API key"})
	orig := append([]Crumb(nil), in...)
	out := localizeAreaCrumbs(adminAreas, "/admin", in, pseudoL(t))
	want := []string{P("Settings"), P("Integrations"), P("API keys"), "New API key"}
	if len(out) != len(want) {
		t.Fatalf("crumbs = %+v", out)
	}
	for i, w := range want {
		if out[i].Label != w {
			t.Errorf("crumb %d = %q, want %q", i, out[i].Label, w)
		}
	}
	if !reflect.DeepEqual(in, orig) {
		t.Errorf("input changed: %+v", in)
	}
	other := []Crumb{{Label: "Settings", Href: "/admin/elsewhere"}, {Label: "Settings"}}
	if got := localizeAreaCrumbs(adminAreas, "/admin", other, pseudoL(t)); !reflect.DeepEqual(got, other) {
		t.Errorf("foreign crumbs rewritten: %+v", got)
	}
}

func TestAreaChromeFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	g := areaChromeRig(t, true)
	registries := func() [][]settingsSectionDef { return [][]settingsSectionDef{settingsRegistry, themeRegistry} }
	english := make([][]settingsSectionDef, 0, 2)
	for _, reg := range registries() {
		cp := make([]settingsSectionDef, len(reg))
		for i, sd := range reg {
			cp[i] = sd
			cp[i].Tabs = append([]settingsTabDef(nil), sd.Tabs...)
		}
		english = append(english, cp)
	}

	anchor := func(t *testing.T, body string, re string) {
		t.Helper()
		if !regexp.MustCompile(re).MatchString(body) {
			t.Errorf("no match for %s", re)
		}
	}
	link := func(label string) string {
		return `class="hm-subnav__link" href="[^"]*"( aria-current="page")?><span>` + regexp.QuoteMeta(escaped(label)) + `</span>`
	}
	tab := func(href, label string) string {
		return `class="hm-tabs__tab" href="` + href + `"( aria-current="page")?>` + regexp.QuoteMeta(escaped(label)) + `</a>`
	}

	t.Run("settings sidebar, head and tabs", func(t *testing.T) {
		body := getArea(t, g, "/admin/settings/seo/titles")
		wantAt(t, body, `<nav class="hm-subnav" aria-label="`, "Settings", `">`)
		wantAt(t, body, `<h2 class="hm-subnav__title hm-visually-hidden">`, "Settings", `</h2>`)
		for _, grp := range []string{"Site", "Publishing", "System"} {
			wantAt(t, body, `<li class="hm-subnav__group" role="presentation">`, grp, `</li>`)
		}
		for _, sd := range settingsRegistry {
			anchor(t, body, link(sd.Label))
		}
		wantAt(t, body, `<div class="hm-section-head__titles"><h1>`, "SEO", `</h1>`)
		wantAt(t, body, `<p class="hm-muted">`, "Titles, descriptions and the variables they use.", `</p>`)
		wantAt(t, body, `<nav class="hm-tabs" aria-label="`, "SEO", `">`)
		seo := settingsRegistry[indexOfSection(t, "seo")]
		if len(seo.Tabs) != 13 {
			t.Fatalf("seo tabs = %d", len(seo.Tabs))
		}
		for _, td := range seo.Tabs {
			anchor(t, body, tab("/admin"+td.Final, td.Label))
		}
		if strings.Contains(body, `hm-tabs__tab" href="/admin/settings/seo/titles" aria-current="page">Titles`) {
			t.Error("a tab label stayed English")
		}
	})

	t.Run("a tab equal to its section reads the section", func(t *testing.T) {
		body := getArea(t, g, "/admin/settings/locales")
		anchor(t, body, tab("/admin/settings/locales", "Locales"))
		anchor(t, body, tab("/admin/settings/locales/texts", "Language texts"))
	})

	t.Run("settings crumbs", func(t *testing.T) {
		body := getArea(t, g, "/admin/settings/api-keys/new")
		trail := `<li><a href="/admin">` + P("Home") + `</a></li>` +
			`<li><a href="/admin/settings">` + P("Settings") + `</a></li>` +
			`<li><a href="/admin/settings/api-keys">` + P("Integrations") + `</a></li>`
		if !strings.Contains(body, trail) {
			t.Errorf("area crumbs are not the pack's:\n%s", firstLines(body, 8))
		}
		anchor(t, body, `<li><a href="/admin/settings/api-keys">`+regexp.QuoteMeta(P("API keys"))+`</a></li>`)
		if !strings.Contains(body, `<li aria-current="page">New API key</li>`) {
			t.Error("the tail crumb is not the handler's English")
		}
	})

	t.Run("theme", func(t *testing.T) {
		body := getArea(t, g, "/admin/theme/menus")
		wantAt(t, body, `<nav class="hm-subnav" aria-label="`, "Theme", `">`)
		for _, sd := range themeRegistry {
			anchor(t, body, link(sd.Label))
		}
		wantAt(t, body, `<div class="hm-section-head__titles"><h1>`, "Menus", `</h1>`)
		wantAt(t, body, `<p class="hm-muted">`, "The navigation menus of your site.", `</p>`)
		crumbs := getArea(t, g, "/admin/theme/menus/new")
		want := `<li><a href="/admin/theme">` + P("Theme") + `</a></li><li><a href="/admin/theme/menus">` + P("Menus") + `</a></li>`
		if !strings.Contains(crumbs, want) {
			t.Errorf("theme crumbs are not the pack's:\n%s", firstLines(crumbs, 8))
		}
	})

	t.Run("English is untouched after a pack request", func(t *testing.T) {
		g.owner.Language = nil // the same Admin now serves English
		en := getArea(t, g, "/admin/settings/seo/titles")
		for _, w := range []string{
			`<nav class="hm-subnav" aria-label="Settings">`,
			`<li class="hm-subnav__group" role="presentation">Publishing</li>`,
			`<h1>SEO</h1><p class="hm-muted">Titles, descriptions and the variables they use.</p>`,
			`hm-tabs__tab" href="/admin/settings/seo/titles" aria-current="page">Titles &amp; meta</a>`,
		} {
			if !strings.Contains(en, w) {
				t.Errorf("English lost %q", w)
			}
		}
		for r, reg := range registries() {
			for i, sd := range reg {
				want := english[r][i]
				if sd.Label != want.Label || sd.Desc != want.Desc || sd.Group != want.Group {
					t.Errorf("section %s changed: %q / %q / %q", want.ID, sd.Label, sd.Desc, sd.Group)
				}
				for j, td := range sd.Tabs {
					if td.Label != want.Tabs[j].Label {
						t.Errorf("tab %s changed: %q, want %q", td.ID, td.Label, want.Tabs[j].Label)
					}
				}
			}
		}
	})
}

func indexOfSection(t *testing.T, id string) int {
	t.Helper()
	for i, sd := range settingsRegistry {
		if sd.ID == id {
			return i
		}
	}
	t.Fatalf("no section %s", id)
	return 0
}
