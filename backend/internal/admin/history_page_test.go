package admin

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
)

// fakeHistory serves a fixed page and records the last query.
type fakeHistory struct {
	page     history.TimelinePage
	err      error
	last     history.TimelineQuery
	earliest time.Time
}

func (f *fakeHistory) Timeline(_ context.Context, q history.TimelineQuery) (history.TimelinePage, error) {
	f.last = q
	return f.page, f.err
}

func (f *fakeHistory) Earliest(context.Context) (time.Time, bool, error) {
	return f.earliest, !f.earliest.IsZero(), nil
}

func fakeAsOfLink(at time.Time, next string) string {
	return "/-/as-of?when=" + url.QueryEscape(at.UTC().Format(time.RFC3339Nano)) + "&next=" + url.QueryEscape(next)
}

func newHistoryRig(t *testing.T, h *fakeHistory, link bool) *rig {
	t.Helper()
	return newRig(t, func(d *Deps) {
		d.History = h
		if link {
			d.AsOfLink = fakeAsOfLink
		}
	})
}

func TestHistoryPage(t *testing.T) {
	t.Parallel()

	h := &fakeHistory{earliest: time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)}
	ents := newFakeEntities()
	sc := ents.addSchema(1, "Page", "page", `{"type":"object"}`, `{}`, false)
	about := ents.addEntity(1, sc, "About us", "about", entity.StatusPublished, `{}`, t0)
	g := newRig(t, func(d *Deps) {
		d.History = h
		d.AsOfLink = fakeAsOfLink
		d.Content.Entities = ents
		d.Content.PublicPath = func(context.Context, *entity.Entity) string { return "/about" }
	})
	h.page = history.TimelinePage{Changes: []history.Change{
		{Kind: history.KindEntityPublished, Verb: history.VerbChanged, At: time.Date(2026, 3, 14, 9, 30, 0, 0, time.UTC), Label: "About us", ObjectID: about.ID.String(), Count: 1, Actor: &g.owner.ID},
		{Kind: history.KindMenuItem, Verb: history.VerbAdded, At: time.Date(2026, 3, 13, 16, 0, 0, 0, time.UTC), Label: "Contact", Count: 3},
		{Kind: history.KindRedirect, Verb: history.VerbRemoved, At: time.Date(2026, 3, 12, 7, 15, 0, 0, time.UTC), Label: "/old", Count: 1, Actor: ptr(uuid.New())},
	}}

	rec := g.do("GET", "/admin/history", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	for _, want := range []string{
		`Entry &#34;About us&#34; updated`, `Menu item &#34;Contact&#34; added and 2 more`, `Redirect &#34;/old&#34; removed`,
		"Owner Olga", "Not recorded", "Unknown user",
		`target="_blank"`, `rel="noopener"`, "/-/as-of?when=2026-03-14T09%3A30%3A00Z",
		"History starts on 5 Jan 2026",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if !strings.Contains(body, `aria-label="View site here, `) {
		t.Error("row button's accessible name must start with its visible text (View site here)")
	}
	if n := strings.Count(body, `aria-label="View site here, `); n != 1 {
		t.Errorf("View site here buttons = %d, want 1 (only the published entry has a page)", n)
	}
	if !strings.Contains(body, "next=%2Fabout") {
		t.Error("the entry row must link its public path")
	}
	if _, wrap, ok := strings.Cut(body, `id="history-older"`); !ok || !strings.Contains(wrap[:strings.Index(wrap, "</div>")], "History starts on") {
		t.Error("the starts-on note must sit inside #history-older, which filter swaps refresh out of band")
	}
	if a, b := strings.Index(body, "About us"), strings.Index(body, "Contact"); a > b {
		t.Error("rows are not newest first")
	}
	if strings.Contains(body, ">Newest<") {
		t.Error("Newest shown on the first page")
	}
	if h.last.Limit != 50 || len(h.last.Kinds) != 0 {
		t.Errorf("query = %+v", h.last)
	}
	compareGolden(t, "pages/history.html", normalizePage(body))
}

func TestHistoryPageEmpty(t *testing.T) {
	t.Parallel()

	g := newHistoryRig(t, &fakeHistory{}, false)
	rec := g.do("GET", "/admin/history", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "No changes yet") || strings.Contains(body, "View site here") || strings.Contains(body, "History starts on") {
		t.Errorf("empty page wrong:\n%s", body)
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	compareGolden(t, "pages/history-empty.html", normalizePage(body))
}

func TestHistoryPageFilters(t *testing.T) {
	t.Parallel()

	h := &fakeHistory{}
	g := newHistoryRig(t, h, true)
	g.a.deps.Site.(*fakeSite).cfg.Timezone = "Europe/Paris"
	cur := history.Cursor{At: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), ID: 7}
	h.page.Next = &history.Cursor{At: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC), ID: 9, End: true}
	h.page.Changes = []history.Change{{Kind: history.KindMenu, Verb: history.VerbChanged, At: time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC), Label: "Main", Count: 1}}

	q := url.Values{"kind": {"menus"}, "from": {"2026-02-01"}, "to": {"2026-03-05"}, "before": {cur.Encode()}}
	rec := g.do("GET", "/admin/history?"+q.Encode(), "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	if !slices.Equal(h.last.Kinds, []history.Kind{history.KindMenu, history.KindMenuItem}) {
		t.Errorf("kinds = %v", h.last.Kinds)
	}
	if want := time.Date(2026, 1, 31, 23, 0, 0, 0, time.UTC); !h.last.From.Equal(want) {
		t.Errorf("from = %v, want %v", h.last.From, want)
	}
	if want := time.Date(2026, 3, 5, 23, 0, 0, 0, time.UTC); !h.last.To.Equal(want) {
		t.Errorf("to = %v, want %v (end of the chosen day, site time)", h.last.To, want)
	}
	if h.last.Before == nil || h.last.Before.ID != 7 {
		t.Errorf("before = %+v", h.last.Before)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "before="+url.QueryEscape(h.page.Next.Encode())) || !strings.Contains(body, ">Older<") {
		t.Error("Older link missing or without the next cursor")
	}
	if !strings.Contains(body, "kind=menus") {
		t.Error("Older link drops the kind filter")
	}
	if !strings.Contains(body, `>Newest<`) || !strings.Contains(body, `href="/admin/history?from=2026-02-01&amp;kind=menus&amp;to=2026-03-05"`) {
		t.Error("Newest link missing or not back to the first page with the filters")
	}
	if strings.Contains(body, "History starts on") {
		t.Error("starts-on line shown before the last page")
	}
}

func TestHistoryPageErrorAndAccess(t *testing.T) {
	t.Parallel()

	g := newHistoryRig(t, &fakeHistory{err: errors.New("boom")}, true)
	if rec := g.do("GET", "/admin/history", "owner-token", nil, nil); rec.Code != 500 {
		t.Errorf("reader error = %d, want 500", rec.Code)
	}
	if rec := g.do("GET", "/admin/history", "editor-token", nil, nil); rec.Code != 403 {
		t.Errorf("editor = %d, want 403", rec.Code)
	}
	if rec := newRig(t).do("GET", "/admin/history", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("no reader = %d, want 404", rec.Code)
	}
}

// countingEntities counts GetEntity calls.
type countingEntities struct {
	*fakeEntities
	gets int
}

func (c *countingEntities) GetEntity(ctx context.Context, id uuid.UUID) (*entity.Entity, error) {
	c.gets++
	return c.fakeEntities.GetEntity(ctx, id)
}

func TestHistoryRowLinksEntityPage(t *testing.T) {
	t.Parallel()

	ents := newFakeEntities()
	schema := ents.addSchema(1, "Page", "page", `{"type":"object"}`, `{}`, false)
	pub := ents.addEntity(1, schema, "About", "about", entity.StatusPublished, `{}`, t0)
	draft := ents.addEntity(2, schema, "Draft", "draft", entity.StatusDraft, `{}`, t0)
	odd := ents.addEntity(3, schema, "Odd", "odd", entity.StatusPublished, `{}`, t0)
	counted := &countingEntities{fakeEntities: ents}

	paths := map[string]string{pub.Slug: "/p/about", draft.Slug: "/p/draft", odd.Slug: "//evil.example/x"}
	h := &fakeHistory{}
	g := newRig(t, func(d *Deps) {
		d.History = h
		d.AsOfLink = fakeAsOfLink
		d.Content.Entities = counted
		d.Content.PublicPath = func(_ context.Context, e *entity.Entity) string { return paths[e.Slug] }
	})
	at := time.Date(2026, 3, 14, 9, 30, 0, 0, time.UTC)
	ch := func(kind history.Kind, verb history.Verb, obj string) history.Change {
		return history.Change{Kind: kind, Verb: verb, At: at, Label: "x", ObjectID: obj, Count: 1}
	}
	h.page = history.TimelinePage{Changes: []history.Change{
		ch(history.KindEntityPublished, history.VerbChanged, pub.ID.String()),
		ch(history.KindEntityPublished, history.VerbAdded, pub.ID.String()),
		ch(history.KindEntityPublished, history.VerbRemoved, pub.ID.String()),
		ch(history.KindEntityPublished, history.VerbChanged, draft.ID.String()),
		ch(history.KindEntityPublished, history.VerbChanged, odd.ID.String()),
		ch(history.KindEntityPublished, history.VerbChanged, "not-a-uuid"),
		ch(history.KindEntityPublished, history.VerbChanged, uuid.NewString()),
		ch(history.KindMenu, history.VerbChanged, pub.ID.String()),
	}}

	rec := g.do("GET", "/admin/history", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if n := strings.Count(body, "next=%2Fp%2Fabout"); n != 2 {
		t.Errorf("entity page links = %d, want 2 (changed + added)", n)
	}
	if n := strings.Count(body, "next=%2Fp%2F"); n != 2 {
		t.Errorf("only the published entry may link its page, got %d /p/ links", n)
	}
	if strings.Contains(body, "evil.example") {
		t.Error("a non-local public path reached the link")
	}
	if n := strings.Count(body, "View site here, "); n != 2 {
		t.Errorf("buttons = %d, want 2 (changed + added of the published entry)", n)
	}
	if strings.Contains(body, `next=%2F"`) || strings.Contains(body, "next=%2F&") {
		t.Error("a row without a public page links the site root")
	}
	// pub (memoised), draft, odd, and the unknown UUID: one lookup each.
	if counted.gets != 4 {
		t.Errorf("GetEntity calls = %d, want 4", counted.gets)
	}
}

// A change with no public page (settings, theme, media) has no "View site
// here" button, and the table drops its actions column.
func TestHistoryRowsWithoutPublicPageHaveNoButton(t *testing.T) {
	t.Parallel()

	h := &fakeHistory{}
	g := newHistoryRig(t, h, true)
	at := time.Date(2026, 3, 14, 9, 30, 0, 0, time.UTC)
	var changes []history.Change
	for _, k := range []history.Kind{history.KindSiteConfig, history.KindThemeSettings, history.KindThemeActive, history.KindMediaMeta} {
		changes = append(changes, history.Change{Kind: k, Verb: history.VerbChanged, At: at, Label: "x", Count: 1})
	}
	h.page = history.TimelinePage{Changes: changes}

	rec := g.do("GET", "/admin/history", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "View site here") {
		t.Error("a row without a public page has a View site here button")
	}
	if strings.Contains(body, "hm-table__actions") {
		t.Error("the actions column renders although no row has an action")
	}
}
