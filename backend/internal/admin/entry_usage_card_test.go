package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/refindex"
)

func sevenUses() *fakeEntryRefs {
	f := &fakeEntryRefs{}
	for range 7 {
		f.uses = append(f.uses, pageUse(14))
	}
	return f
}

func TestUsageCardDetailsForm(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	path := "/admin/entities/" + fid(11).String()
	lacks(t, c.get(t, "owner-token", path, ""), `Used in 7`, `id="usage"`)

	c.a.deps.Content.EntryRefs = sevenUses()
	body := c.get(t, "owner-token", path, "")
	has(t, body, `id="usage"`, `Used in 7 places`, `Show all 7`, `<code class="hm-usage__type">Page</code>`)
	card := body[strings.Index(body, `id="usage"`):]
	if n := strings.Count(card[:strings.Index(card, "<details")], "<li>"); n != 5 {
		t.Errorf("%d rows before the disclosure, want 5", n)
	}
	if n := strings.Count(card[strings.Index(card, "<details"):strings.Index(card, "</details>")], "<li>"); n != 2 {
		t.Errorf("%d rows inside the disclosure, want 2", n)
	}
}

func TestUsageCardOneMenuUse(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	c.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{{Kind: refindex.KindMenuItem, UserID: "m1", FieldPath: "i1", Name: "Main menu", Detail: "Hours"}}}
	body := c.get(t, "owner-token", "/admin/entities/"+fid(11).String(), "")
	has(t, body, `Used in 1 place`, `<a href="/admin/theme/menus/m1">Main menu</a>`, `Hours`)
	lacks(t, body, `Show all`, `Used in 1 places`)
}

func TestUsageCardBlogEditor(t *testing.T) {
	t.Parallel()
	r := newBlogRig(t)
	lacks(t, r.get(t, "owner-token", r.path(), ""), `be-usage`)
	r.a.deps.Content.EntryRefs = sevenUses()
	body := r.get(t, "owner-token", r.path(), "")
	has(t, body, `id="be-usage"`, `Used in 7 places`)
	if i, j := strings.Index(body, `id="be-usage"`), strings.Index(body, `id="be-tabpanel-seo"`); i < 0 || i > j {
		t.Errorf("the card is not in the Post panel (%d, %d)", i, j)
	}
}

func TestUsageConfirmDialog(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	path := "/admin/entities/" + fid(12).String()
	c.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{pageUse(11), pageUse(14)}}
	body := c.get(t, "owner-token", path, "")
	has(t, body, ` data-hm-usage-dialog="usage-save"`, `<dialog class="hm-dialog" id="usage-save"`, `Save “Beta service”?`,
		`these 2 pages`, `<code>/services/alpha</code>`, `<code>/services/about</code>`, `data-hm-usage-ok`, `data-hm-usage-unpublish hidden`)
	lacks(t, body, `data-hm-usage-live`) // Beta is a draft
	i := strings.Index(body, `id="hm-entityform"`)
	if end := strings.Index(body[i:], "</form>"); i < 0 || strings.Index(body, `id="usage-save"`) < i+end {
		t.Error("the dialog is inside the editor form")
	}

	c.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{pageUse(11)}}
	has(t, c.get(t, "owner-token", "/admin/entities/"+fid(14).String(), ""), `data-hm-usage-live`, `this page:`)
}

func TestUsageConfirmDraftUsersOnly(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	draft := pageUse(12)
	draft.Status = "draft"
	c.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{draft}}
	body := c.get(t, "owner-token", "/admin/entities/"+fid(11).String(), "")
	has(t, body, `Used in 1 place`)
	lacks(t, body, `data-hm-usage-dialog`, `<dialog class="hm-dialog" id="usage-save"`)
}

func TestUsageConfirmBlogEditor(t *testing.T) {
	t.Parallel()
	r := newBlogRig(t)
	r.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{pageUse(11)}}
	body := r.get(t, "owner-token", r.path(), "")
	has(t, body, ` data-hm-usage-dialog="be-usage-save"`, `id="be-usage-save"`, `/blog/alpha`)
	i := strings.Index(body, `id="hm-be"`)
	if end := strings.Index(body[i:], "</form>"); i < 0 || strings.Index(body, `id="be-usage-save"`) < i+end {
		t.Error("the dialog is inside the blog form")
	}
}

// The save confirmation counts distinct pages only; the menu is named as an
// every-page row, not added to the count.
func TestUsageConfirmCountsPagesOnly(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	c.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{
		pageUse(14), pageUse(12),
		{Kind: refindex.KindMenuItem, UserID: "m1", FieldPath: "i1", Name: "Main menu", Detail: "Hours"},
	}}
	body := c.get(t, "owner-token", "/admin/entities/"+fid(11).String(), "")
	has(t, body, `these 2 pages, and on every page through the places marked “Every page”:`, `Every page <span class="hm-muted">Main menu</span>`)
	lacks(t, body, `these 3 pages`)
}
