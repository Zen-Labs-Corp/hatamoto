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
