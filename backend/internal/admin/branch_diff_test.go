package admin

import (
	"context"
	"encoding/json/jsontext"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
)

// itemOf is a branch item of kind for target with payload p.
func itemOf(t *testing.T, kind changeset.Kind, target string, p any) changeset.BranchItem {
	t.Helper()
	raw, err := jsonx.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return changeset.BranchItem{ID: 1, Kind: kind, Op: changeset.OpUpsert, TargetID: target, Payload: raw, Rev: 1}
}

func TestBranchDiffEntityFields(t *testing.T) {
	s, _, _, live, ctx := branchEntityRig(t)
	a := &Admin{}
	a.deps.Content.Entities = s
	live.Attributes = jsontext.Value(`{"title":"North Studio"}`)
	it := itemOf(t, changeset.KindEntity, live.ID.String(), changeset.EntityPayload{
		Schema: "page", Name: live.Name, Slug: live.Slug, Locale: live.Locale, Status: string(live.Status),
		Attributes: jsontext.Value(`{"title":"Studio North"}`)})
	// The request is on the branch; the Live column must still read live.
	d, err := a.branchDiff(ctx(), it)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Rows) != 1 || d.Rows[0].Path != "attributes.title" || d.Rows[0].Kind != "changed" ||
		d.Rows[0].Left != "North Studio" || d.Rows[0].Right != "Studio North" {
		t.Fatalf("rows = %+v, want one changed attributes.title row, live on the left", d.Rows)
	}
	if d.LiveMissing || d.BranchMissing {
		t.Errorf("missing flags = %v/%v, want none", d.LiveMissing, d.BranchMissing)
	}
}

func TestBranchDiffEntityNewAndDeleted(t *testing.T) {
	s, _, _, live, ctx := branchEntityRig(t)
	a := &Admin{}
	a.deps.Content.Entities = s
	fresh := itemOf(t, changeset.KindEntity, "", changeset.EntityPayload{Schema: "page", Name: "New", Slug: "new", Locale: "en", Attributes: jsontext.Value(`{}`)})
	fresh.SourceKey = newKeyPrefix + uuid.NewString()
	d, err := a.branchDiff(ctx(), fresh)
	if err != nil || !d.LiveMissing || d.BranchMissing || len(d.Rows) == 0 || d.Rows[0].Left != "" {
		t.Fatalf("new entry diff = %+v, %v; want LiveMissing and an empty Live column", d, err)
	}
	del := changeset.BranchItem{Kind: changeset.KindEntity, Op: changeset.OpDelete, TargetID: live.ID.String(), Rev: 1}
	d, err = a.branchDiff(ctx(), del)
	if err != nil || !d.BranchMissing || d.LiveMissing || len(d.Rows) == 0 || d.Rows[0].Right != "" {
		t.Fatalf("delete diff = %+v, %v; want BranchMissing and an empty Branch column", d, err)
	}
}

func TestBranchDiffSettingsByKey(t *testing.T) {
	fake, _ := newFakeBranches("QA branch")
	fake.liveSettings = map[string]jsontext.Value{"site_settings:site:company_name": jsontext.Value(`"Live Co"`)}
	a := &Admin{}
	a.deps.Branches = fake
	it := itemOf(t, changeset.KindSiteSettings, "site:company_name", changeset.SettingPayload{Value: jsontext.Value(`"Branch Co"`)})
	d, err := a.branchDiff(context.Background(), it)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Rows) != 1 || d.Rows[0].Path != "company_name" || d.Rows[0].Left != "Live Co" || d.Rows[0].Right != "Branch Co" {
		t.Fatalf("rows = %+v, want one company_name row, Live Co against Branch Co", d.Rows)
	}
}

func TestBranchDiffMenuWholeTree(t *testing.T) {
	l, _, _, menus, _, _, ctx := branchStoreRig(t)
	home, about, team := "/", "/about", "/team"
	l.menu.Items = []*menu.MenuItem{
		{Label: "Home", URL: &home},
		{Label: "About", URL: &about, Children: []*menu.MenuItem{{Label: "Team", URL: &team}}},
	}
	a := &Admin{}
	a.deps.Growth.Menus = menus
	crew := "/crew"
	it := itemOf(t, changeset.KindMenu, l.menu.ID.String(), changeset.MenuPayload{Name: "Main", Slug: "main", Items: []menu.ReplaceItem{
		{Label: "Home", URL: &home, Parent: -1}, {Label: "About", URL: &about, Parent: -1}, {Label: "Crew", URL: &crew, Parent: 1}}})
	d, err := a.branchDiff(ctx(), it)
	if err != nil {
		t.Fatal(err)
	}
	wantLive := []string{"Home (/)", "About (/about)", "  Team (/team)"}
	wantBranch := []string{"Home (/)", "About (/about)", "  Crew (/crew)"}
	if !equalLines(d.LiveTree, wantLive) || !equalLines(d.BranchTree, wantBranch) {
		t.Fatalf("trees = %q / %q, want %q / %q", d.LiveTree, d.BranchTree, wantLive, wantBranch)
	}
}

// equalLines reports whether a and b hold the same lines.
func equalLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
