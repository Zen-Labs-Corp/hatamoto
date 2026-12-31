package admin

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/refindex"
)

// fakeEntryRefs is a canned EntryRefStore.
type fakeEntryRefs struct {
	uses   []refindex.UseView
	total  int // 0: len(uses)
	err    error
	counts map[uuid.UUID]int
	calls  int
}

func (f *fakeEntryRefs) Uses(_ context.Context, _ uuid.UUID, limit int) ([]refindex.UseView, int, error) {
	f.calls++
	if f.err != nil {
		return nil, 0, f.err
	}
	total := f.total
	if total == 0 {
		total = len(f.uses)
	}
	return f.uses, total, nil
}

func (f *fakeEntryRefs) CountByTargets(_ context.Context, _ []uuid.UUID) (map[uuid.UUID]int, error) {
	f.calls++
	return f.counts, f.err
}

func pageUse(n int) refindex.UseView {
	id := fid(n)
	return refindex.UseView{Kind: refindex.KindEntity, UserID: id.String(), FieldPath: "related", Name: "Page", Status: "published", EntityID: &id}
}

func usageRig(t *testing.T, f *fakeEntryRefs) (*usagePanel, *contentRig) {
	t.Helper()
	c := newContentRig(t)
	if f != nil {
		c.a.deps.Content.EntryRefs = f
	}
	target, err := c.ents.GetEntity(context.Background(), fid(14))
	if err != nil {
		t.Fatal(err)
	}
	return c.a.usagePanel(httptest.NewRequest("GET", "/", nil), target, "usage"), c
}

func TestUsagePanelHidden(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]*fakeEntryRefs{
		"no dep":  nil,
		"no uses": {},
		"error":   {err: errors.New("boom")},
	} {
		if p, _ := usageRig(t, f); p != nil {
			t.Errorf("%s: panel = %+v, want nil", name, p)
		}
	}
}

func TestUsagePanelSplitsRows(t *testing.T) {
	t.Parallel()
	f := &fakeEntryRefs{}
	for _, n := range []int{11, 11, 11, 11, 11, 11, 11} {
		f.uses = append(f.uses, pageUse(n))
	}
	p, _ := usageRig(t, f)
	if p == nil || p.Total != 7 || len(p.Rows) != 5 || len(p.More) != 2 || p.Capped {
		t.Fatalf("panel = %+v", p)
	}
	if got := p.Rows[0]; got.Kind != "Page" || got.Href != "/admin/entities/"+fid(11).String() {
		t.Errorf("row = %+v", got)
	}
	if len(p.LivePaths) != 1 || p.LivePaths[0] != "/services/alpha" || p.PageCount != 1 {
		t.Errorf("live paths = %v, count %d", p.LivePaths, p.PageCount)
	}
	if p.CardID != "usage" || p.DialogID != "usage-save" || p.EntryName != "About us" || !p.Live {
		t.Errorf("panel = %+v", p)
	}
	f.total = 250
	if p, _ = usageRig(t, f); !p.Capped {
		t.Error("total beyond the listed rows must be Capped")
	}
}

// TestUsagePanelEmbedCountsAsLivePage checks an embed use from a published page lists its path.
func TestUsagePanelEmbedCountsAsLivePage(t *testing.T) {
	t.Parallel()
	u := pageUse(11)
	u.Kind = refindex.KindEmbed
	u.FieldPath = "hours.friday"
	p, _ := usageRig(t, &fakeEntryRefs{uses: []refindex.UseView{u}})
	if p == nil || len(p.LivePaths) != 1 || p.LivePaths[0] != "/services/alpha" || p.PageCount != 1 {
		t.Fatalf("panel = %+v", p)
	}
}

func TestUsagePanelDraftMenuTheme(t *testing.T) {
	t.Parallel()
	draft := pageUse(12)
	draft.Status = "draft"
	f := &fakeEntryRefs{uses: []refindex.UseView{
		pageUse(11), draft,
		{Kind: refindex.KindMenuItem, UserID: "m1", FieldPath: "i1", Name: "Main menu", Detail: "Hours"},
		{Kind: refindex.KindThemeSetting, UserID: "bold", FieldPath: "footer", Name: "bold", Detail: "footer"},
	}}
	p, _ := usageRig(t, f)
	if !p.Rows[1].Draft || p.Rows[0].Draft {
		t.Errorf("draft flags: %+v", p.Rows)
	}
	if len(p.LivePaths) != 1 {
		t.Errorf("a draft user has no live path: %v", p.LivePaths)
	}
	if strings.Join(p.EveryPage, "|") != "Main menu|Theme “bold” settings" || p.PageCount != 1 || !p.NeedsConfirm() {
		t.Errorf("every page = %v, count %d", p.EveryPage, p.PageCount)
	}
	if got := p.Rows[2]; got.Kind != "Menu" || got.Detail != "Hours" || got.Href != "/admin/theme/menus/m1" {
		t.Errorf("menu row = %+v", got)
	}
	if got := p.Rows[3]; got.Kind != "Theme" || got.Href != "/admin/theme/themes/bold/settings" {
		t.Errorf("theme row = %+v", got)
	}
}

func TestUsageText(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		p    *usagePanel
		want string
	}{
		{nil, ""},
		{&usagePanel{Total: 1, LivePaths: []string{"/contact"}}, "Used in 1 place: /contact."},
		{&usagePanel{Total: 2, LivePaths: []string{"/contact", "/hours"}}, "Used in 2 places: /contact and /hours."},
		{&usagePanel{Total: 3, LivePaths: []string{"/contact", "/hours", "/a"}}, "Used in 3 places: /contact, /hours and 1 more."},
		{&usagePanel{Total: 8, LivePaths: []string{"/contact", "/hours", "/a", "/b", "/c", "/d", "/e", "/f"}}, "Used in 8 places: /contact, /hours and 6 more."},
		{&usagePanel{Total: 2}, "Used in 2 places."},
	} {
		if got := usageText(adminEnglish(), tc.p); got != tc.want {
			t.Errorf("usageText = %q, want %q", got, tc.want)
		}
	}
}
