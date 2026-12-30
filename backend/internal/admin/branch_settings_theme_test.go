package admin

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
)

// twoKeySchema is a theme schema with two top-level keys.
const twoKeySchema = `{"type":"object","properties":{"accent":{"type":"string","title":"Accent word","default":"teal"},"slogan":{"type":"string","title":"Slogan","default":"Hello"}}}`

// themeBranchRig is a site branch rig whose active theme, sunrise, has two settings.
func themeBranchRig(t *testing.T) (siteBranchRig, *fakePackages) {
	t.Helper()
	_, pk, fp := newPackageRig(t)
	pk.themeSchema = []byte(twoKeySchema)
	pk.settings = map[string]any{"accent": "teal", "slogan": "Hello"}
	pk.schemas = map[string][]byte{"dusk": []byte(twoKeySchema)}
	g := newSiteBranchRig(t, func(d *Deps) { d.Growth.Plugins, d.Growth.Packages = fp, pk })
	return g, pk
}

func TestBranchSettingsNeedsOwnerOrAdminTheme(t *testing.T) {
	g, pk := themeBranchRig(t)
	const route = "/admin/theme/themes/sunrise/settings"
	form := url.Values{"accent": {"rose"}, "slogan": {"Hello"}}
	if rec := g.do(http.MethodPost, route, "editor-token", form, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("editor POST = %d, want 403", rec.Code)
	}
	if len(g.fake.saves) != 0 {
		t.Fatalf("an editor staged %v", g.fake.saves)
	}
	if rec := g.do(http.MethodPost, route, "owner-token", form, nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("owner POST = %d: %s", rec.Code, rec.Body.String())
	}
	if len(g.fake.saves) != 1 {
		t.Fatalf("saves = %+v, want one", g.fake.saves)
	}
	if len(pk.saved) != 0 {
		t.Errorf("SaveThemeSettings was called on a branch: %v", pk.saved)
	}

	g.sessions.byToken["owner-token"].BranchID = nil
	body := g.do(http.MethodGet, route, "owner-token", nil, nil).Body.String()
	for _, absent := range []string{"hm_branch_items", "hm_branch_reset", "Changed on branch"} {
		if strings.Contains(body, absent) {
			t.Errorf("the live page contains %q", absent)
		}
	}
}

func TestBranchThemeSettingsItem(t *testing.T) {
	g, pk := themeBranchRig(t)
	rec := g.do(http.MethodPost, "/admin/theme/themes/sunrise/settings", "owner-token", url.Values{"accent": {"rose"}, "slogan": {"Hello"}}, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST = %d: %s", rec.Code, rec.Body.String())
	}
	if len(g.fake.saves) != 1 || g.fake.saves[0].Item.TargetID != "sunrise:accent" || g.fake.saves[0].Item.Kind != changeset.KindThemeSettings {
		t.Fatalf("saves = %+v, want one item sunrise:accent", g.fake.saves)
	}
	if len(pk.saved) != 0 || *g.flushed != 0 || len(*g.audits) != 0 {
		t.Errorf("live write: saved %v, flushed %d, audits %d", pk.saved, *g.flushed, len(*g.audits))
	}
	// The page shows the branch value and offers a reset.
	body := g.do(http.MethodGet, "/admin/theme/themes/sunrise/settings", "owner-token", nil, nil).Body.String()
	for _, want := range []string{`value="rose"`, "Changed on branch", "Live: teal", `name="hm_branch_reset" value="accent"`} {
		if !strings.Contains(body, want) {
			t.Errorf("branch page lacks %q", want)
		}
	}
}

func TestBranchThemeSettingsInactiveRefused(t *testing.T) {
	g, _ := themeBranchRig(t)
	rec := g.do(http.MethodPost, "/admin/theme/themes/dusk/settings", "owner-token", url.Values{"accent": {"rose"}}, nil)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Switch to Live to change this.") {
		t.Fatalf("POST = %d, want 409 with the live-only text", rec.Code)
	}
	if len(g.fake.saves) != 0 {
		t.Errorf("staged %v", g.fake.saves)
	}
}

func TestBranchThemeSettingsResetDropsItem(t *testing.T) {
	g, _ := themeBranchRig(t)
	g.do(http.MethodPost, "/admin/theme/themes/sunrise/settings", "owner-token", url.Values{"accent": {"rose"}, "slogan": {"Hello"}}, nil)
	tok := g.fake.items[g.b.ID][0].Token()
	rec := g.do(http.MethodPost, "/admin/theme/themes/sunrise/settings", "owner-token", url.Values{
		"accent": {"rose"}, "slogan": {"Hello"}, branchResetField: {"accent"}, branchItemsField: {`{"accent":"` + tok + `"}`},
	}, nil)
	if rec.Code != http.StatusSeeOther || len(g.fake.items[g.b.ID]) != 0 {
		t.Fatalf("reset = %d, items %v; want the item dropped", rec.Code, g.fake.items[g.b.ID])
	}
}

func TestBranchSettingsThemeGolden(t *testing.T) {
	g, _ := themeBranchRig(t)
	g.fake.items[g.b.ID] = []changeset.BranchItem{{
		Kind: changeset.KindThemeSettings, Op: changeset.OpUpsert, TargetID: "sunrise:accent",
		Payload: []byte(`{"value":"rose"}`), Rev: 1, SavedBy: &uuid.UUID{},
	}}
	page := g.do(http.MethodGet, "/admin/theme/themes/sunrise/settings", "owner-token", nil, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("GET = %d", page.Code)
	}
	a11yOK(t, page.Body.String())
	compareGolden(t, "pages/growth-settings-theme-branch.html", normalizePage(page.Body.String()))
}
