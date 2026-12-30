package admin

import (
	"encoding/json/jsontext"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/themestrings"
)

// stringsBranchRig is a site branch rig whose active theme, sunrise, declares two strings and overrides both in en.
func stringsBranchRig(t *testing.T) siteBranchRig {
	t.Helper()
	g := newSiteBranchRig(t, func(d *Deps) {
		d.Growth.Packages = &fakePackages{
			enabled:      map[string]bool{},
			themes:       []ThemeInfo{{Name: "default", Builtin: true}, {Name: "sunrise", Version: "1.0.0", Active: true}},
			themeStrings: themestrings.Decl{"search": "Search", "pager_next": "Next"},
		}
	})
	g.site.cfg.ThemeExtra = jsontext.Value(`{"socialLinks":{"github":"https://g.example"},"themeStrings":{"sunrise":{"en":{"search":"Find","pager_next":"Older"}}}}`)
	return g
}

const stringsRoute = "/admin/theme/strings"

func TestBranchSettingsNeedsOwnerOrAdminStrings(t *testing.T) {
	g := stringsBranchRig(t)
	form := url.Values{"locale": {"en"}, "s_search": {"Seek"}, "s_pager_next": {"Older"}}
	if rec := g.do(http.MethodPost, stringsRoute, "editor-token", form, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("editor POST = %d, want 403", rec.Code)
	}
	if len(g.fake.saves) != 0 {
		t.Fatalf("an editor staged %v", g.fake.saves)
	}
	if rec := g.do(http.MethodPost, stringsRoute, "owner-token", form, nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("owner POST = %d: %s", rec.Code, rec.Body.String())
	}
	if len(g.fake.saves) != 1 {
		t.Fatalf("saves = %+v, want one", g.fake.saves)
	}

	g.sessions.byToken["owner-token"].BranchID = nil
	body := g.do(http.MethodGet, stringsRoute, "owner-token", nil, nil).Body.String()
	for _, absent := range []string{"hm_branch_items", "hm_branch_reset", "Changed on branch"} {
		if strings.Contains(body, absent) {
			t.Errorf("the live page contains %q", absent)
		}
	}
}

func TestBranchThemeStringsStagePerKey(t *testing.T) {
	g := stringsBranchRig(t)
	before := string(g.site.cfg.ThemeExtra)
	rec := g.do(http.MethodPost, stringsRoute, "owner-token", url.Values{"locale": {"en"}, "s_search": {"Seek"}, "s_pager_next": {" "}}, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST = %d: %s", rec.Code, rec.Body.String())
	}
	got := map[string]string{}
	for _, s := range g.fake.saves {
		got[s.Item.TargetID] = s.Item.Op
	}
	want := map[string]string{
		"site:theme_extra.themeStrings.sunrise.en.search":     changeset.OpUpsert,
		"site:theme_extra.themeStrings.sunrise.en.pager_next": changeset.OpDelete,
	}
	if !maps.Equal(got, want) {
		t.Fatalf("staged %v, want %v", got, want)
	}
	if string(g.site.cfg.ThemeExtra) != before || *g.flushed != 0 || len(*g.audits) != 0 {
		t.Errorf("live write: theme_extra %s, flushed %d, audits %d", g.site.cfg.ThemeExtra, *g.flushed, len(*g.audits))
	}

	// The page shows the branch texts: the changed one, the cleared one, and the live text to reset to.
	body := g.do(http.MethodGet, stringsRoute, "owner-token", nil, nil).Body.String()
	for _, w := range []string{`value="Seek"`, "Changed on branch", "Live: Find", "Live: Older", `name="hm_branch_reset" value="theme_extra.themeStrings.sunrise.en.search"`} {
		if !strings.Contains(body, w) {
			t.Errorf("branch page lacks %q", w)
		}
	}
}

func TestBranchThemeStringsResetAndEqualLiveDrop(t *testing.T) {
	g := stringsBranchRig(t)
	post := func(extra url.Values) {
		t.Helper()
		form := url.Values{"locale": {"en"}, "s_search": {"Seek"}, "s_pager_next": {"Older"}}
		for k, v := range extra {
			form[k] = v
		}
		if rec := g.do(http.MethodPost, stringsRoute, "owner-token", form, nil); rec.Code != http.StatusSeeOther {
			t.Fatalf("POST = %d: %s", rec.Code, rec.Body.String())
		}
	}
	post(nil)
	tok := g.fake.items[g.b.ID][0].Token()
	items := `{"theme_extra.themeStrings.sunrise.en.search":"` + tok + `"}`

	// Typing the live text again drops the item.
	post(url.Values{"s_search": {"Find"}, branchItemsField: {items}})
	if len(g.fake.items[g.b.ID]) != 0 {
		t.Fatalf("items = %v, want none after saving the live text", g.fake.items[g.b.ID])
	}

	// Reset drops the item too.
	post(nil)
	tok = g.fake.items[g.b.ID][0].Token()
	post(url.Values{branchResetField: {"theme_extra.themeStrings.sunrise.en.search"}, branchItemsField: {`{"theme_extra.themeStrings.sunrise.en.search":"` + tok + `"}`}})
	if len(g.fake.items[g.b.ID]) != 0 {
		t.Fatalf("items = %v, want none after reset", g.fake.items[g.b.ID])
	}
}

func TestBranchSettingsStringsGolden(t *testing.T) {
	g := stringsBranchRig(t)
	g.fake.items[g.b.ID] = []changeset.BranchItem{{
		Kind: changeset.KindSiteSettings, Op: changeset.OpUpsert, TargetID: "site:theme_extra.themeStrings.sunrise.en.search",
		Payload: []byte(`{"value":"Seek"}`), Rev: 1, SavedBy: &uuid.UUID{},
	}}
	page := g.do(http.MethodGet, stringsRoute, "owner-token", nil, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("GET = %d", page.Code)
	}
	a11yOK(t, page.Body.String())
	compareGolden(t, "pages/settings-theme-strings-branch.html", normalizePage(page.Body.String()))
}
