package admin

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
)

// branchGrowthRig is a content rig with menu and redirect stores whose owner session works on a branch.
func branchGrowthRig(t *testing.T) (*contentRig, *fakeBranches, *branch.Branch, *fakeMenus, *fakeRedirects) {
	t.Helper()
	fake, b := newFakeBranches("QA branch")
	fm, fr := newFakeMenus(), newFakeRedirects()
	c := newContentRigWith(t, func(d *Deps) {
		d.Branches = fake
		d.Growth.Menus, d.Growth.Redirects = fm, fr
	})
	c.sessions.byToken["owner-token"].BranchID = &b.ID
	return c, fake, b, fm, fr
}

// savedKinds lists the kind of each item the fake branch store was asked to save.
func savedKinds(f *fakeBranches) []changeset.Kind {
	var out []changeset.Kind
	for _, s := range f.saves {
		out = append(out, s.Item.Kind)
	}
	return out
}

func TestBranchTermSaveStages(t *testing.T) {
	c, fake, _, _, _ := branchGrowthRig(t)
	path := "/admin/settings/taxonomies/terms/" + fid(32).String()
	rec := c.post(path, url.Values{"name": {"Press room"}, "slug": {"press-room"}, "parent": {""}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("term save = %d: %s", rec.Code, rec.Body.String())
	}
	if got := savedKinds(fake); len(got) != 1 || got[0] != changeset.KindTerm {
		t.Fatalf("branch saves = %v, want one term item", got)
	}
	for _, tm := range c.terms.terms {
		if tm.ID == fid(32) && tm.Name != "Press" {
			t.Errorf("the live term changed to %q", tm.Name)
		}
	}
	body := c.do(http.MethodGet, path, "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "Press room") || !strings.Contains(body, "Save to branch") || !strings.Contains(body, `name="hm_branch_item"`) {
		t.Error("the term editor on a branch lacks the branch version, the token or the button")
	}
}

func TestBranchMenuSaveStages(t *testing.T) {
	c, fake, _, fm, _ := branchGrowthRig(t)
	m := fm.add("Main", "header")
	f := itemForm("Main menu", [4]string{"Home", "custom", "0", "/"})
	rec := c.post("/admin/theme/menus/"+m.ID.String(), f)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("menu save = %d: %s", rec.Code, rec.Body.String())
	}
	if got := savedKinds(fake); len(got) != 1 || got[0] != changeset.KindMenu {
		t.Fatalf("branch saves = %v, want one menu item", got)
	}
	if len(fm.replaced) != 0 {
		t.Error("the live menu store was written")
	}
	if body := c.do(http.MethodGet, "/admin/theme/menus/"+m.ID.String(), "owner-token", nil, nil).Body.String(); !strings.Contains(body, "Save to branch") {
		t.Error("the menu editor on a branch lacks Save to branch")
	}
}

func TestBranchRedirectSaveStages(t *testing.T) {
	c, fake, _, _, fr := branchGrowthRig(t)
	rd := fr.add("/old", "/new", 301)
	path := "/admin/settings/redirects/" + rd.ID.String() + "/edit"
	rec := c.post(path, url.Values{"source": {"/old"}, "target": {"/newer"}, "code": {"301"}, "active": {"1"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("redirect save = %d: %s", rec.Code, rec.Body.String())
	}
	if got := savedKinds(fake); len(got) != 1 || got[0] != changeset.KindRedirect {
		t.Fatalf("branch saves = %v, want one redirect item", got)
	}
	if fr.rules[rd.ID].TargetURL != "/new" {
		t.Errorf("the live redirect changed to %q", fr.rules[rd.ID].TargetURL)
	}
}

func TestBranchMediaCaptionRefused(t *testing.T) {
	c, fake, _, _, _ := branchGrowthRig(t)
	path := "/admin/media/" + fid(51).String()
	rec := c.post(path, url.Values{"alt_text": {"The team"}, "caption": {"A new caption"}, "credit": {""}})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Switch to Live to change this.") {
		t.Fatalf("caption change = %d, want 409 with the live-only text: %s", rec.Code, rec.Body.String())
	}
	if len(fake.saves) != 0 || c.media.updates != 0 {
		t.Errorf("a refused save wrote: %d branch saves, %d live updates", len(fake.saves), c.media.updates)
	}
	// An alt text change alone is staged.
	rec = c.post(path, url.Values{"alt_text": {"The whole team"}, "caption": {""}, "credit": {""}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("alt change = %d: %s", rec.Code, rec.Body.String())
	}
	if got := savedKinds(fake); len(got) != 1 || got[0] != changeset.KindMedia || c.media.updates != 0 {
		t.Errorf("alt save: branch saves %v, live updates %d", got, c.media.updates)
	}
	body := c.do(http.MethodGet, path, "owner-token", nil, nil).Body.String()
	if strings.Contains(body, "Replace file") || !strings.Contains(body, "Switch to Live to change this.") {
		t.Error("the media detail on a branch shows the Replace form or lacks the notice")
	}
}

func TestBranchMediaUploadGoesLive(t *testing.T) {
	c, fake, _, _, _ := branchGrowthRig(t)
	n := len(c.media.files)
	rec := c.upload(t, "/admin/media/upload", map[string][]byte{"new.png": png1x1}, true)
	if rec.Code != http.StatusSeeOther || len(c.media.files) != n+1 {
		t.Fatalf("upload = %d with %d files, want the file stored live: %s", rec.Code, len(c.media.files), rec.Body.String())
	}
	if len(fake.saves) != 0 {
		t.Errorf("an upload was staged on the branch: %v", fake.saves)
	}
}
