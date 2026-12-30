package admin

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/changeset"
)

// designPost is the Colours and fonts form with every field at its default; set overrides fields.
func designPost(g siteBranchRig, set url.Values) url.Values {
	f := designFrom(&g.site.cfg)
	form := url.Values{"primary": {f.Primary}, "secondary": {f.Secondary}, "accent": {f.Accent}, "background": {f.Background}, "text": {f.Text},
		"font": {f.Font}, "heading_font": {f.HeadingFont}, "radius_sm": {f.RadiusSm}, "radius_md": {f.RadiusMd}, "radius_lg": {f.RadiusLg}}
	for k, v := range set {
		form[k] = v
	}
	return form
}

func TestBranchSettingsNeedsOwnerOrAdminDesign(t *testing.T) {
	g := newSiteBranchRig(t)
	form := designPost(g, url.Values{"primary": {"#112233"}})
	if rec := g.do(http.MethodPost, "/admin/theme/colours", "editor-token", form, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("editor POST = %d, want 403", rec.Code)
	}
	if len(g.fake.saves) != 0 {
		t.Fatalf("an editor staged %v", g.fake.saves)
	}
	if rec := g.do(http.MethodPost, "/admin/theme/colours", "owner-token", form, nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("owner POST = %d: %s", rec.Code, rec.Body.String())
	}
	if len(g.fake.saves) != 1 {
		t.Fatalf("saves = %+v, want one", g.fake.saves)
	}

	g.sessions.byToken["owner-token"].BranchID = nil
	body := g.do(http.MethodGet, "/admin/theme/colours", "owner-token", nil, nil).Body.String()
	for _, absent := range []string{"hm_branch_items", "hm_branch_reset", "Changed on branch"} {
		if strings.Contains(body, absent) {
			t.Errorf("the live page contains %q", absent)
		}
	}
}

func TestBranchDesignSaveStagesPerKey(t *testing.T) {
	g := newSiteBranchRig(t)
	before := g.site.cfg
	if rec := g.do(http.MethodPost, "/admin/theme/colours", "owner-token", designPost(g, url.Values{"primary": {"#112233"}}), nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("POST = %d: %s", rec.Code, rec.Body.String())
	}
	if len(g.fake.saves) != 1 || g.fake.saves[0].Item.TargetID != "site:primary_color" || g.fake.saves[0].Item.Kind != changeset.KindSiteSettings {
		t.Fatalf("saves = %+v, want one item site:primary_color", g.fake.saves)
	}
	if g.site.cfg.PrimaryColor != before.PrimaryColor || string(g.site.cfg.ThemeExtra) != string(before.ThemeExtra) {
		t.Errorf("the live design changed: %+v", g.site.cfg)
	}
	if *g.flushed != 0 || len(*g.audits) != 0 {
		t.Errorf("flushed %d times, %d audit rows; want none", *g.flushed, len(*g.audits))
	}

	// A second save on top of the branch value changes only the accent.
	g.fake.saves = nil
	form := designPost(g, url.Values{"primary": {"#112233"}, "accent": {"#abcdef"}})
	tok := g.fake.items[g.b.ID][0].Token()
	form.Set(branchItemsField, `{"primary_color":"`+tok+`"}`)
	if rec := g.do(http.MethodPost, "/admin/theme/colours", "owner-token", form, nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("second POST = %d: %s", rec.Code, rec.Body.String())
	}
	if len(g.fake.saves) != 1 || g.fake.saves[0].Item.TargetID != "site:theme_extra.colors.accent" {
		t.Fatalf("saves = %+v, want only site:theme_extra.colors.accent", g.fake.saves)
	}
}

func TestBranchDesignResetDropsItem(t *testing.T) {
	g := newSiteBranchRig(t)
	g.do(http.MethodPost, "/admin/theme/colours", "owner-token", designPost(g, url.Values{"primary": {"#112233"}}), nil)
	tok := g.fake.items[g.b.ID][0].Token()
	form := designPost(g, url.Values{"primary": {"#112233"}})
	form.Set(branchResetField, "primary_color")
	form.Set(branchItemsField, `{"primary_color":"`+tok+`"}`)
	if rec := g.do(http.MethodPost, "/admin/theme/colours", "owner-token", form, nil); rec.Code != http.StatusSeeOther || len(g.fake.items[g.b.ID]) != 0 {
		t.Fatalf("reset = %d, items %v; want the item dropped", rec.Code, g.fake.items[g.b.ID])
	}
}

func TestBranchSettingsDesignGolden(t *testing.T) {
	g := newSiteBranchRig(t)
	g.site.cfg.PrimaryColor = "#0a5cff"
	g.fake.items[g.b.ID] = []changeset.BranchItem{{
		Kind: changeset.KindSiteSettings, Op: changeset.OpUpsert, TargetID: "site:primary_color",
		Payload: []byte(`{"value":"#112233"}`), Rev: 1, SavedBy: &uuid.UUID{},
	}}
	page := g.do(http.MethodGet, "/admin/theme/colours", "owner-token", nil, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("GET = %d", page.Code)
	}
	body := page.Body.String()
	for _, want := range []string{"#112233", "Live: #0a5cff", "Changed on branch"} {
		if !strings.Contains(body, want) {
			t.Errorf("the branch page lacks %q", want)
		}
	}
	compareGolden(t, "pages/settings-design-branch.html", normalizePage(body))
}

// The builder's Site styles drawer posts in fetch mode without item tokens; on a branch that save must be refused,
// not staged (a second save would read as stale and a revert would be dropped silently).
func TestBranchDesignFetchSaveRefused(t *testing.T) {
	g := newSiteBranchRig(t)
	form := designPost(g, url.Values{"primary": {"#112233"}})
	for range 2 {
		rec := g.do(http.MethodPost, "/admin/theme/colours", "owner-token", form, map[string]string{"X-Hm-Fetch": "1"})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Switch to Live to change this.") {
			t.Fatalf("fetch POST = %d %s, want the live-only refusal", rec.Code, rec.Body.String())
		}
	}
	if len(g.fake.saves) != 0 || len(g.fake.drops) != 0 {
		t.Fatalf("saves %+v drops %v, want none", g.fake.saves, g.fake.drops)
	}
}

// Reset drops only allowlisted keys, and each key needs the permission that saves it.
func TestBranchResetOnlyAllowlistedKeys(t *testing.T) {
	g := newSiteBranchRig(t)
	for _, path := range []string{"custom_domain", "theme_extra.colors", "site_access_password_hash"} {
		form := designPost(g, nil)
		form.Set(branchResetField, path)
		if rec := g.do(http.MethodPost, "/admin/theme/colours", "owner-token", form, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("reset %q = %d, want 400", path, rec.Code)
		}
	}
	if len(g.fake.drops) != 0 {
		t.Fatalf("drops = %v, want none", g.fake.drops)
	}
	for path, want := range map[string]authz.Action{
		"company_name": authz.ActionSettingsManage, "tagline": authz.ActionSettingsManage,
		"logo_url": authz.ActionSettingsManage, "favicon_url": authz.ActionSettingsManage,
		"primary_color": authz.ActionThemeManage, "theme_extra.colors.text": authz.ActionThemeManage,
		"theme_extra.themeStrings.sunrise.en.search": authz.ActionThemeManage,
	} {
		if got := siteSettingAction(path); got != want {
			t.Errorf("siteSettingAction(%q) = %v, want %v", path, got, want)
		}
	}
}
