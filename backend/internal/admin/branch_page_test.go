package admin

import (
	"encoding/json/jsontext"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/refindex"
)

// pageItems is one item of each kind, with ids 1 to 6 in the order of changeset.Kind values below.
func pageItems(t *testing.T) []changeset.BranchItem {
	t.Helper()
	page := itemOf(t, changeset.KindEntity, fid(12).String(), changeset.EntityPayload{Schema: "service", Name: "Beta service", Slug: "beta", Locale: "en", Attributes: jsontext.Value(`{"summary":"Second"}`)})
	page.ID = 1
	menuIt := itemOf(t, changeset.KindMenu, fid(60).String(), changeset.MenuPayload{Name: "Main", Slug: "main", Items: []menu.ReplaceItem{{Label: "Home", Parent: -1}}})
	menuIt.ID = 2
	site := itemOf(t, changeset.KindSiteSettings, "site:company_name", changeset.SettingPayload{Value: jsontext.Value(`"Acme"`)})
	site.ID = 3
	theme := itemOf(t, changeset.KindThemeSettings, "sunrise:accent", changeset.SettingPayload{Value: jsontext.Value(`"#fff"`)})
	theme.ID = 4
	fresh := itemOf(t, changeset.KindEntity, "", changeset.EntityPayload{Schema: "service", Name: "Fresh", Slug: "fresh", Locale: "en", Attributes: jsontext.Value(`{}`)})
	fresh.SourceKey, fresh.ID = newKeyPrefix+fid(70).String(), 5
	redir := itemOf(t, changeset.KindRedirect, fid(61).String(), changeset.RedirectPayload{SourcePath: "/old", Target: "/new", Status: 301})
	redir.ID = 6
	return []changeset.BranchItem{page, menuIt, site, theme, fresh, redir}
}

func TestBranchPageGroups(t *testing.T) {
	c, _, b, _, _ := branchGrowthRig(t)
	groups, n, err := c.a.branchPage(httptest.NewRequest("GET", "/", nil), b, pageItems(t))
	if err != nil || n != 0 {
		t.Fatalf("branchPage = %v conflicts, %v", n, err)
	}
	want := []string{"Pages (2)", "Menus (1)", "Terms (0)", "Redirects (1)", "Media (0)", "Theme settings (1)", "Site settings (1)"}
	if len(groups) != len(want) {
		t.Fatalf("%d groups, want %d", len(groups), len(want))
	}
	for i, g := range groups {
		if g.Title != want[i] || g.Count != len(g.Items) {
			t.Errorf("group %d = %q (count %d, %d items), want %q", i, g.Title, g.Count, len(g.Items), want[i])
		}
	}
	if l := groups[5].Items[0].Label; l != "sunrise: accent" {
		t.Errorf("theme item label = %q", l)
	}
	if l := groups[6].Items[0].Label; l != "company_name" {
		t.Errorf("site item label = %q", l)
	}
	if groups[0].Items[0].Diff == nil || groups[0].Items[0].Conflict != nil {
		t.Errorf("first page = %+v, want a diff and no conflict", groups[0].Items[0])
	}
}

func TestBranchPageConflictView(t *testing.T) {
	c, fake, b, _, _ := branchGrowthRig(t)
	items := pageItems(t)
	based := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	items[0].BasedAt = &based
	fake.conflicts[b.ID] = []changeset.BranchConflict{
		{ItemID: 1, Kind: changeset.KindEntity, Key: fid(12).String(), Reasons: []changeset.ConflictReason{changeset.ConflictLiveChanged}, LiveToken: "v5"},
		{ItemID: 5, Kind: changeset.KindEntity, Key: newKeyPrefix + fid(70).String(), Reasons: []changeset.ConflictReason{changeset.ConflictURLTaken}, ClashID: fid(11).String()},
	}
	groups, n, err := c.a.branchPage(httptest.NewRequest("GET", "/", nil), b, items)
	if err != nil || n != 2 {
		t.Fatalf("branchPage = %v conflicts, %v; want 2", n, err)
	}
	changed, taken := groups[0].Items[0], groups[0].Items[1]
	if changed.Conflict == nil || changed.Conflict.Label != "Changed on live since 3 Dec 2026" || !changed.Conflict.CanKeep || !changed.Open {
		t.Errorf("changed item conflict = %+v", changed.Conflict)
	}
	if changed.Conflict.LiveToken != "v5" {
		t.Errorf("live token = %q, want the compared one", changed.Conflict.LiveToken)
	}
	if want := "/admin/branches/" + b.ID.String() + "/items/1/keep"; changed.Conflict.KeepAction != want {
		t.Errorf("keep action = %q, want %q", changed.Conflict.KeepAction, want)
	}
	if taken.Conflict == nil || taken.Conflict.CanKeep || !strings.Contains(taken.Conflict.Label, "/services/alpha taken on live") {
		t.Errorf("url-taken conflict = %+v, want no Keep branch", taken.Conflict)
	}
}

func TestBranchPageClosedBranchHasNoConflictCheck(t *testing.T) {
	c, fake, b, _, _ := branchGrowthRig(t)
	fake.conflicts[b.ID] = []changeset.BranchConflict{{ItemID: 1, Kind: changeset.KindEntity, Reasons: []changeset.ConflictReason{changeset.ConflictLiveChanged}}}
	closed := *b
	closed.Status = branch.StatusMerged
	groups, n, err := c.a.branchPage(httptest.NewRequest("GET", "/", nil), &closed, pageItems(t))
	if err != nil || n != 0 || groups[0].Items[0].Conflict != nil || groups[0].Items[0].Diff != nil {
		t.Fatalf("closed branch: %d conflicts, %+v, %v; want none and no diff", n, groups[0].Items[0], err)
	}
}

func TestBranchAlsoChangesPages(t *testing.T) {
	c, _, b, _, _ := branchGrowthRig(t)
	it := itemOf(t, changeset.KindEntity, fid(12).String(), changeset.EntityPayload{Schema: "service", Name: "Beta service", Slug: "beta", Locale: "en", Attributes: jsontext.Value(`{}`)})
	it.ID = 1
	r := httptest.NewRequest("GET", "/", nil)

	groups, _, err := c.a.branchPage(r, b, []changeset.BranchItem{it})
	if err != nil || groups[0].Items[0].Also != nil {
		t.Fatalf("no index: Also = %+v, %v; want nil", groups[0].Items[0].Also, err)
	}
	c.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{pageUse(11), pageUse(14)}}
	groups, _, err = c.a.branchPage(r, b, []changeset.BranchItem{it})
	if err != nil {
		t.Fatal(err)
	}
	also := groups[0].Items[0].Also
	if also == nil || also.PageCount != 2 || len(also.LivePaths) != 2 || also.LivePaths[0] != "/services/alpha" || also.LivePaths[1] != "/services/about" {
		t.Fatalf("Also = %+v, want 2 pages with their paths", also)
	}
}
