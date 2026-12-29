package admin

import (
	"context"
	"html"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/refindex"
)

func usageCounts(n map[int]int) *fakeEntryRefs {
	f := &fakeEntryRefs{counts: map[uuid.UUID]int{}}
	for k, v := range n {
		f.counts[fid(k)] = v
	}
	return f
}

// rowActions is the markup of the list row that carries label, up to the next row.
func rowOf(t *testing.T, body, name string) string {
	t.Helper()
	i := strings.Index(body, name)
	if i < 0 {
		t.Fatalf("no row for %s", name)
	}
	if j := strings.Index(body[i:], "</tr>"); j > 0 {
		return body[i : i+j]
	}
	return body[i:]
}

func TestUsageWarnListRows(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	f := usageCounts(map[int]int{11: 2})
	c.a.deps.Content.EntryRefs = f
	body := c.get(t, "owner-token", "/admin/entities?type=service&status=published", "")
	alpha := rowOf(t, body, "Alpha service")
	has(t, alpha, `is used in 2 places. Unpublishing removes it from those pages.`, `is used in 2 places. “Alpha service” and its version history will be deleted.`)
	if f.calls != 2 { // the counts, then the uses of the published row
		t.Errorf("%d usage queries for the page, want 1", f.calls)
	}
	body = c.get(t, "owner-token", "/admin/entities?type=service", "")
	lacks(t, rowOf(t, body, "Beta service"), `is used in`)
}

// The list-row Unpublish confirm names the uses, five at most, then "and N more".
func TestUsageWarnListRowListsUses(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	uses := []refindex.UseView{pageUse(12), pageUse(13), {Kind: refindex.KindMenuItem, UserID: "main", Name: "Main menu", Detail: "Hours"}}
	f := usageCounts(map[int]int{11: 7})
	f.uses, f.total = uses, 7
	c.a.deps.Content.EntryRefs = f
	body := c.get(t, "owner-token", "/admin/entities?type=service&status=published", "")
	has(t, rowOf(t, body, "Alpha service"), `is used in 7 places: Page Page, Page Page, Menu Main menu (Hours) and 4 more. Unpublishing removes it from those pages.`)
}

func TestUsageWarnNoDep(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	body := c.get(t, "owner-token", "/admin/entities?type=service&status=published", "")
	lacks(t, body, `is used in`)
	has(t, body, `“Alpha service” and its version history will be deleted. This cannot be undone.`)
}

func TestUsageWarnDeleteConfirmPage(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	c.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{pageUse(14), pageUse(12)}}
	body := c.get(t, "owner-token", "/admin/entities/"+fid(11).String()+"/delete", "")
	has(t, body, `Used in 2 places: /services/about and /services/beta.`, `The entity and its version history will be deleted.`)
}

func TestUsageWarnEditorDelete(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	path := "/admin/entities/" + fid(11).String()
	has(t, c.get(t, "owner-token", path, ""), `data-hm-confirm="This entity and its version history will be deleted. This cannot be undone."`)
	c.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{pageUse(14)}}
	has(t, c.get(t, "owner-token", path, ""), `data-hm-confirm="Used in 1 place: /services/about. This entity and its version history`)

	r := newBlogRig(t)
	r.a.deps.Content.EntryRefs = &fakeEntryRefs{uses: []refindex.UseView{pageUse(14)}}
	has(t, r.get(t, "owner-token", r.path(), ""), `data-hm-confirm="Used in 1 place: /blog/about. This entity and its version history`)
}

func TestUsageWarnBulk(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	c.a.deps.Content.EntryRefs = usageCounts(map[int]int{11: 2, 12: 3})
	ids := []string{fid(11).String(), fid(12).String(), fid(13).String()}
	for action, want := range map[string]string{"delete": "Delete 3 entities?", "draft": "Move to draft 3 entities?", "archive": "Archive 3 entities?"} {
		rec := c.post("/admin/entities/bulk", url.Values{"action": {action}, "id": ids})
		if rec.Code != 200 {
			t.Fatalf("%s: %d", action, rec.Code)
		}
		has(t, rec.Body.String(), want, `2 of the selected entries are used in 5 places.`)
	}
	// Confirmed, the action runs; publish never asks.
	if rec := c.post("/admin/entities/bulk", url.Values{"action": {"draft"}, "confirmed": {"1"}, "id": ids[:1]}); rec.Code != 303 {
		t.Errorf("confirmed draft = %d", rec.Code)
	}
	if rec := c.post("/admin/entities/bulk", url.Values{"action": {"publish"}, "id": ids[:2]}); rec.Code != 303 {
		t.Errorf("publish = %d", rec.Code)
	}
	// Nothing used: no confirmation page.
	c.a.deps.Content.EntryRefs = &fakeEntryRefs{}
	if rec := c.post("/admin/entities/bulk", url.Values{"action": {"archive"}, "id": ids[:1]}); rec.Code != 303 {
		t.Errorf("unused archive = %d", rec.Code)
	}
}

// A confirmed Unpublish of a used entry posts what the dialog posts: the link's
// data-hm-post with its data-hm-confirm-fields (the script reads both). Without
// the fields the status is missing and the handler answers 400.
func TestUsageWarnUnpublishConfirmPosts(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	c.a.deps.Content.EntryRefs = usageCounts(map[int]int{11: 2})
	body := c.get(t, "owner-token", "/admin/entities?type=service&status=published", "")
	alpha := rowOf(t, body, "Alpha service")
	i := strings.Index(alpha, `Unpublishing removes it`)
	if i < 0 {
		t.Fatal("no unpublish confirm link")
	}
	start := strings.LastIndex(alpha[:i], "<a ")
	tag := alpha[start : start+strings.Index(alpha[start:], ">")]
	attr := func(name string) string {
		m := regexp.MustCompile(` ` + name + `="([^"]*)"`).FindStringSubmatch(tag)
		if m == nil {
			t.Fatalf("link has no %s: %s", name, tag)
		}
		return html.UnescapeString(m[1])
	}
	var pairs [][2]string
	if err := jsonx.Unmarshal([]byte(attr("data-hm-confirm-fields")), &pairs); err != nil {
		t.Fatal(err)
	}
	form := url.Values{}
	for _, p := range pairs {
		form.Set(p[0], p[1])
	}
	rec := c.post(attr("data-hm-post"), form)
	if rec.Code != 303 {
		t.Fatalf("confirmed unpublish = %d\n%s", rec.Code, rec.Body.String())
	}
	e, _ := c.ents.GetEntity(context.Background(), fid(11))
	if e.Status != entity.StatusDraft {
		t.Errorf("status = %s, want draft", e.Status)
	}
}
