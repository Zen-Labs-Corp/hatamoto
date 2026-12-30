package admin

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/siteconfig"
)

// siteBranchRig is a branch rig with the site settings store, the cache flush count and the audit rows observable.
type siteBranchRig struct {
	*rig
	fake    *fakeBranches
	b       *branch.Branch
	site    *fakeSite
	flushed *int
	audits  *[]AuditEvent
}

func newSiteBranchRig(t *testing.T, extra ...func(*Deps)) siteBranchRig {
	t.Helper()
	fake, b := newFakeBranches("QA branch")
	var flushed int
	var audits []AuditEvent
	g := newRig(t, func(d *Deps) {
		d.Branches = fake
		d.Invalidate = func(context.Context) { flushed++ }
		d.Audit = func(_ context.Context, e AuditEvent) { audits = append(audits, e) }
		for _, m := range extra {
			m(d)
		}
	})
	g.sessions.byToken["owner-token"].BranchID = &b.ID
	g.sessions.byToken["editor-token"].BranchID = &b.ID
	site := g.a.deps.Site.(*fakeSite)
	site.cfg.Tagline = "Live tagline"
	site.cfg.LogoURL = "/media/live.png"
	return siteBranchRig{rig: g, fake: fake, b: b, site: site, flushed: &flushed, audits: &audits}
}

// identityForm is what the Identity form posts on a branch: the locked fields are disabled, so they are not sent.
func identityForm(name, tagline, logo, favicon string) url.Values {
	return url.Values{"name": {name}, "tagline": {tagline}, "logo": {logo}, "favicon": {favicon}}
}

func (g siteBranchRig) assertLiveUntouched(t *testing.T, before siteconfig.Config) {
	t.Helper()
	if g.site.cfg.CompanyName != before.CompanyName || g.site.cfg.Tagline != before.Tagline || g.site.cfg.LogoURL != before.LogoURL || g.site.cfg.FaviconURL != before.FaviconURL {
		t.Errorf("the live site settings changed: %+v", g.site.cfg)
	}
	if *g.flushed != 0 || len(*g.audits) != 0 {
		t.Errorf("a branch save flushed %d times and wrote %d audit rows, want none", *g.flushed, len(*g.audits))
	}
}

func TestBranchSettingsNeedsOwnerOrAdminIdentity(t *testing.T) {
	g := newSiteBranchRig(t)
	const route = "/admin/settings/general/identity"
	if rec := g.do(http.MethodPost, route, "editor-token", identityForm("Renamed", "Live tagline", "/media/live.png", ""), nil); rec.Code != http.StatusForbidden {
		t.Fatalf("editor POST = %d, want 403", rec.Code)
	}
	if len(g.fake.saves) != 0 {
		t.Fatalf("an editor staged %v", g.fake.saves)
	}
	if rec := g.do(http.MethodPost, route, "owner-token", identityForm("Renamed", "Live tagline", "/media/live.png", ""), nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("owner POST = %d, want 303: %s", rec.Code, rec.Body.String())
	}
	if len(g.fake.saves) != 1 || g.fake.saves[0].Item.TargetID != "site:company_name" {
		t.Fatalf("saves = %+v, want one item site:company_name", g.fake.saves)
	}

	// Branches are on but the session works on Live: the page carries no branch markup.
	g.sessions.byToken["owner-token"].BranchID = nil
	body := g.do(http.MethodGet, "/admin/settings/general", "owner-token", nil, nil).Body.String()
	for _, absent := range []string{"hm_branch_items", "hm_branch_reset", "Changed on branch"} {
		if strings.Contains(body, absent) {
			t.Errorf("the live page contains %q", absent)
		}
	}
}

func TestBranchSiteSettingsRefusesSecrets(t *testing.T) {
	for name, form := range map[string]url.Values{
		"domain":   {"name": {"Acme Site"}, "domain": {"www.example.org"}},
		"language": {"name": {"Acme Site"}, "language": {"fr"}},
		"timezone": {"name": {"Acme Site"}, "timezone": {"Europe/Paris"}},
		"url":      {"name": {"Acme Site"}, "url": {"https://other.example"}},
	} {
		g := newSiteBranchRig(t)
		before := g.site.cfg
		rec := g.do(http.MethodPost, "/admin/settings/general/identity", "owner-token", form, nil)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Switch to Live to change this.") {
			t.Errorf("%s: POST = %d, want 409 with the live-only text", name, rec.Code)
		}
		if len(g.fake.saves) != 0 {
			t.Errorf("%s: staged %v", name, g.fake.saves)
		}
		g.assertLiveUntouched(t, before)
	}
}

func TestBranchSiteSaveStagesPerKey(t *testing.T) {
	g := newSiteBranchRig(t)
	before := g.site.cfg
	rec := g.do(http.MethodPost, "/admin/settings/general/identity", "owner-token", identityForm("Renamed", "A new tagline", "/media/live.png", ""), nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST = %d: %s", rec.Code, rec.Body.String())
	}
	var got []string
	for _, s := range g.fake.saves {
		got = append(got, s.Item.TargetID)
		if s.Item.Kind != changeset.KindSiteSettings || s.Item.Op != changeset.OpUpsert {
			t.Errorf("item %+v is not a site_settings upsert", s.Item)
		}
	}
	if strings.Join(got, ",") != "site:company_name,site:tagline" {
		t.Errorf("staged %v, want company_name and tagline only (logo is unchanged)", got)
	}
	g.assertLiveUntouched(t, before)

	// The page now shows the branch values, marks the changed keys and offers a reset.
	body := g.do(http.MethodGet, "/admin/settings/general", "owner-token", nil, nil).Body.String()
	for _, want := range []string{"A new tagline", "Changed on branch", `name="hm_branch_reset" value="tagline"`, "Live: Live tagline", `name="hm_branch_items"`} {
		if !strings.Contains(body, want) {
			t.Errorf("branch page lacks %q", want)
		}
	}
}

func TestBranchSiteResetDropsItem(t *testing.T) {
	g := newSiteBranchRig(t)
	g.do(http.MethodPost, "/admin/settings/general/identity", "owner-token", identityForm("Acme Site", "A new tagline", "/media/live.png", ""), nil)
	it := g.fake.items[g.b.ID][0]
	rec := g.do(http.MethodPost, "/admin/settings/general/identity", "owner-token", url.Values{
		"name": {"Acme Site"}, "tagline": {"A new tagline"}, branchResetField: {"tagline"}, branchItemsField: {`{"tagline":"` + it.Token() + `"}`},
	}, nil)
	if rec.Code != http.StatusSeeOther || len(g.fake.items[g.b.ID]) != 0 || len(g.fake.drops) != 1 {
		t.Fatalf("reset = %d, items %v, drops %v; want the item dropped", rec.Code, g.fake.items[g.b.ID], g.fake.drops)
	}
}

func TestBranchSiteSaveEqualLiveDrops(t *testing.T) {
	g := newSiteBranchRig(t)
	g.do(http.MethodPost, "/admin/settings/general/identity", "owner-token", identityForm("Acme Site", "A new tagline", "/media/live.png", ""), nil)
	it := g.fake.items[g.b.ID][0]
	rec := g.do(http.MethodPost, "/admin/settings/general/identity", "owner-token", url.Values{
		"name": {"Acme Site"}, "tagline": {"Live tagline"}, "logo": {"/media/live.png"}, branchItemsField: {`{"tagline":"` + it.Token() + `"}`},
	}, nil)
	if rec.Code != http.StatusSeeOther || len(g.fake.items[g.b.ID]) != 0 {
		t.Fatalf("save equal to live = %d, items %v; want the item dropped", rec.Code, g.fake.items[g.b.ID])
	}
	if len(g.fake.saves) != 1 {
		t.Errorf("saves = %d, want only the first", len(g.fake.saves))
	}
}

func TestBranchSettingsGeneralGolden(t *testing.T) {
	g := newSiteBranchRig(t)
	g.fake.items[g.b.ID] = []changeset.BranchItem{{
		Kind: changeset.KindSiteSettings, Op: changeset.OpUpsert, TargetID: "site:tagline",
		Payload: []byte(`{"value":"A branch tagline"}`), Rev: 1, SavedBy: &uuid.UUID{},
	}}
	page := g.do(http.MethodGet, "/admin/settings/general", "owner-token", nil, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("GET = %d", page.Code)
	}
	compareGolden(t, "pages/settings-general-branch.html", normalizePage(page.Body.String()))
}
