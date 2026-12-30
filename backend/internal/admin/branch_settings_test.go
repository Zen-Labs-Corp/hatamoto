package admin

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/user"
)

// settingsReq is a settings POST of role as seen by a handler on the branch of g.
func settingsReq(g *rig, b *branchReq, role user.Role, form url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/admin/settings/general/identity", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ctx := context.WithValue(r.Context(), userKey, &CurrentUser{ID: uuid.NewString(), Role: string(role)})
	return r.WithContext(contextWithBranch(ctx, b))
}

func TestBranchSettingsNeedsOwnerOrAdmin(t *testing.T) {
	g, fake, b := branchRig(t)
	br := &branchReq{B: b}
	changes := []branchSetting{{Path: "company_name", Value: jsontext.Value(`"New"`)}, {Path: "tagline", Value: jsontext.Value(`"Same"`)}}
	live := map[string]jsontext.Value{"company_name": jsontext.Value(`"Old"`), "tagline": jsontext.Value(`"Same"`)}

	w := httptest.NewRecorder()
	r := settingsReq(g, br, user.RoleEditor, url.Values{})
	if !g.a.stageSettings(w, r, authz.ActionSettingsManage, changeset.KindSiteSettings, "site", live, changes) || w.Code != http.StatusForbidden {
		t.Fatalf("editor stage = %d, want 403 and answered", w.Code)
	}
	w = httptest.NewRecorder()
	r = settingsReq(g, br, user.RoleEditor, url.Values{branchResetField: {"tagline"}})
	if !g.a.resetSetting(w, r, authz.ActionSettingsManage, changeset.KindSiteSettings, "site", "/back") || w.Code != http.StatusForbidden {
		t.Fatalf("editor reset = %d, want 403 and answered", w.Code)
	}
	if len(fake.saves) != 0 || len(fake.drops) != 0 {
		t.Fatalf("an editor reached the branch store: %v %v", fake.saves, fake.drops)
	}

	w = httptest.NewRecorder()
	r = settingsReq(g, br, user.RoleOwner, url.Values{})
	if g.a.stageSettings(w, r, authz.ActionSettingsManage, changeset.KindSiteSettings, "site", live, changes) {
		t.Fatalf("owner stage answered: %d %s", w.Code, w.Body.String())
	}
	if len(fake.saves) != 1 || fake.saves[0].Item.TargetID != "site:company_name" {
		t.Fatalf("saves = %+v, want one item site:company_name", fake.saves)
	}

	// A key saved on the branch whose value is set back to live drops its item.
	tok := fake.items[b.ID][0].Token()
	w = httptest.NewRecorder()
	r = settingsReq(g, br, user.RoleOwner, url.Values{branchItemsField: {`{"company_name":"` + tok + `"}`}})
	back := []branchSetting{{Path: "company_name", Value: jsontext.Value(`"Old"`)}}
	if g.a.stageSettings(w, r, authz.ActionSettingsManage, changeset.KindSiteSettings, "site", live, back) {
		t.Fatalf("owner drop answered: %d %s", w.Code, w.Body.String())
	}
	if len(fake.drops) != 1 || len(fake.items[b.ID]) != 0 {
		t.Fatalf("drops = %v items = %v, want the item dropped", fake.drops, fake.items[b.ID])
	}
}

func TestBranchSettingsLiveOnlyScreens(t *testing.T) {
	g, fake, _ := branchRig(t)
	for _, p := range []string{"/admin/settings/email", "/admin/settings/privacy", "/admin/settings/seo/general", "/admin/settings/locales"} {
		rec := g.do(http.MethodGet, p, "owner-token", nil, nil)
		if !strings.Contains(rec.Body.String(), "Switch to Live to change this.") {
			t.Errorf("GET %s = %d without the live-only notice", p, rec.Code)
		}
		if p == "/admin/settings/locales" {
			p = "/admin/settings/locales/add"
		}
		rec = g.do(http.MethodPost, p, "owner-token", url.Values{"x": {"1"}}, nil)
		if rec.Code != http.StatusConflict {
			t.Errorf("POST %s = %d, want 409", p, rec.Code)
		}
	}
	if len(fake.saves) != 0 {
		t.Errorf("a refused write reached the branch store: %v", fake.saves)
	}
}

func TestBranchSettingsLiveOnlyCarveOuts(t *testing.T) {
	for _, p := range []string{"/theme/colours", "/theme/strings", "/theme/themes/x/settings", "/settings/general", "/settings/taxonomies", "/settings/redirects"} {
		if liveOnly(p) {
			t.Errorf("liveOnly(%q) = true, want false", p)
		}
	}
	for _, p := range []string{"/theme/themes", "/theme/themes/x", "/settings/email", "/settings/seo", "/settings/locales", "/settings/types"} {
		if !liveOnly(p) {
			t.Errorf("liveOnly(%q) = false, want true", p)
		}
	}
}
