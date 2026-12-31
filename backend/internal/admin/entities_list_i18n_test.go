package admin

import (
	"errors"
	"fmt"
	"html"
	"html/template"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/user"
)

// escaped is the pseudo text of english as it appears in an HTML attribute or text.
func escaped(english string, args ...i18n.Arg) string {
	return template.HTMLEscapeString(i18n.Format(i18ntest.Pseudo(english), args...))
}

func TestEntityListFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	t.Run("all view", func(t *testing.T) {
		t.Parallel()
		c, control := pseudoEditorRig(t, func(c *contentRig) {
			c.a.deps.Content.EntryRefs = usageCounts(map[int]int{11: 2})
			c.ents.ents[fid(12)].BylineOrg = true
			hub := c.ents.addEntity(70, c.page, "Sydney hub", "sydney", entity.StatusPublished, `{}`, t0)
			for i := 0; i < 2; i++ {
				e := c.ents.addEntity(71+i, c.service, fmt.Sprintf("Sydney svc %d", i), fmt.Sprintf("sydney-svc-%d", i), entity.StatusPublished, `{"summary":"x"}`, t0)
				e.ParentID = &hub.ID
			}
			at := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Minute)
			if err := c.unpub.SetUnpublish(t.Context(), fid(14), at, ""); err != nil {
				t.Fatal(err)
			}
		})
		body := c.do("GET", "/admin/entities", "owner-token", nil, nil).Body.String()
		wantOwn(t, body, control, "Pages, posts and other content on your site.", "All types", "Search titles and URLs", "All entities", "Manage entity types")
		wantOwn(t, body, control, "Any parent", "All authors", "All terms", "Updated from", "Updated to", "Type", "Children", "Site organisation",
			"Unpublishing removes it from those pages.", "Unpublish", "Duplicate", "View on site")
		if want := i18n.Format(P("{n} entities"), i18n.N(7)); !strings.Contains(body, want) {
			t.Errorf("missing the count %q", want)
		}
		// words shared with other pages are anchored to their markup
		wantAt(t, body, `</svg>`, "Create", "<svg")
		wantAt(t, body, `<h1>`, "Content", "</h1>")
		for _, st := range []string{"All", "Published", "Draft", "Scheduled", "Archived"} {
			wantAt(t, body, `hm-segmented__btn">`, st, " ")
		}
		wantAt(t, body, `sort=name">`, "Title", "<svg")
		wantAt(t, body, `>`, "Status", "<")
		wantAt(t, body, `>`, "Updated", "<")
		wantAt(t, body, `>`, "Author", "<")
		alpha := rowOf(t, body, "Alpha service")
		wantAt(t, alpha, `>`, "Edit", "<")
		wantAt(t, alpha, `>`, "Delete", "<")
		wantAt(t, alpha, `>`, "Published", "<")
		wantAt(t, rowOf(t, body, "About us"), `>`, "Settings", "<")
		if want := `data-hm-confirm="` + escaped("“{name}” and its version history will be deleted. This cannot be undone.", i18n.A("name", "Beta service")); !strings.Contains(rowOf(t, body, "Beta service"), want) {
			t.Errorf("missing the row delete confirm %q", want)
		}
		wantAt(t, rowOf(t, body, "Beta service"), `>`, "Draft", "<")
		wantAt(t, rowOf(t, body, "Beta service"), `>`, "Publish", "<")
		wantAt(t, rowOf(t, body, "Gamma service"), `>`, "Archived", "<")
		if want := `data-hm-bulk-confirm="` + escaped("Delete {n} selected entities? This cannot be undone."); !strings.Contains(body, want) {
			t.Errorf("missing the bulk delete confirm %q (the {n} stays for the script)", want)
		}
		for _, bulk := range []string{"Publish", "Move to draft", "Archive"} {
			wantAt(t, body, `>`, bulk, "<")
		}
		// the table chrome follows the pack too
		wantOwn(t, body, control, "Filters", "Default", "SEO", "Columns")
		if want := `aria-label="` + escaped("Select {label}", i18n.A("label", "Alpha service")); !strings.Contains(body, want) {
			t.Errorf("missing the row checkbox label %q", want)
		}
		if want := `aria-label="` + escaped("Actions for {name}", i18n.A("name", "Alpha service")); !strings.Contains(body, want) {
			t.Errorf("missing the row menu label %q", want)
		}
	})

	t.Run("one type", func(t *testing.T) {
		t.Parallel()
		c, control := pseudoEditorRig(t, nil)
		body := c.do("GET", "/admin/entities?type=service", "owner-token", nil, nil).Body.String()
		// the count: 3 services; "{n} services" for many, "{n} service" for one
		wantOwn(t, body, control, "Reorder", "Export CSV")
		if want := i18n.Format(P("{n} {noun}"), i18n.N(3), i18n.A("noun", "services")); !strings.Contains(body, want) {
			t.Errorf("missing the description %q", want)
		}
		if want := i18n.Format(P("New {type}"), i18n.A("type", "service")); !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
		one := c.do("GET", "/admin/entities?type=page", "owner-token", nil, nil).Body.String()
		if want := i18n.Format(P("{n} {noun}"), i18n.N(1), i18n.A("noun", "page")); !strings.Contains(one, want) {
			t.Errorf("missing the singular description %q", want)
		}
	})

	t.Run("filters and chips", func(t *testing.T) {
		t.Parallel()
		c, control := pseudoEditorRig(t, nil)
		path := "/admin/entities?from=2026-01-01&to=2026-01-31&author=" + fid(41).String() + "&term=" + fid(31).String()
		body := c.do("GET", path, "owner-token", nil, nil).Body.String()
		day := func(d string) string {
			tm, _ := parseDay(d, time.UTC)
			return fmtDate(tm)
		}
		for _, want := range []string{
			i18n.Format(P("Updated from {date}"), i18n.A("date", day("2026-01-01"))),
			i18n.Format(P("Updated to {date}"), i18n.A("date", day("2026-01-31"))),
			i18n.Format(P("Author: {name}"), i18n.A("name", "Ada Writer")),
			i18n.Format(P("Term: {name}"), i18n.A("name", "category: News")),
		} {
			if !strings.Contains(body, want) {
				t.Errorf("missing the chip %q", want)
			}
		}
		wantOwn(t, body, control, "Updated from", "Updated to", "All authors", "All terms")
		wantAt(t, body, `>`, "Author", "<")
		wantAt(t, body, `>`, "Term", "<")
	})

	t.Run("parent filter and unpublish date", func(t *testing.T) {
		t.Parallel()
		at := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Minute)
		c, control := pseudoEditorRig(t, func(c *contentRig) {
			root := c.ents.addEntity(60, c.page, "Region home", "region", entity.StatusPublished, `{}`, t0)
			c.ents.ents[fid(11)].ParentID = &root.ID
			if err := c.unpub.SetUnpublish(t.Context(), fid(11), at, ""); err != nil {
				t.Fatal(err)
			}
		})
		body := c.do("GET", "/admin/entities", "owner-token", nil, nil).Body.String()
		wantOwn(t, body, control, "Any parent")
		wantAt(t, body, `>`, "Parent", "<")
		if want := i18n.Format(P("Published, ends {date}"), i18n.A("date", at.Format("2 Jan"))); !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	})

	t.Run("empty list and sort", func(t *testing.T) {
		t.Parallel()
		c, control := pseudoEditorRig(t, nil)
		body := c.do("GET", "/admin/entities?q=zzzz", "owner-token", nil, nil).Body.String()
		wantOwn(t, body, control, "No entities match", "Try other filters, or create the first one.", "Create entity")
		page := c.do("GET", "/admin/entities?type=page&sort=manual", "owner-token", nil, nil).Body.String()
		wantAt(t, page, `<option value="manual" selected>`, "Manual order", "</option>")
		wantAt(t, page, `<option value="updated">`, "Updated", "</option>")
		wantAt(t, page, `>`, "Sort", "<")
	})

	t.Run("no types", func(t *testing.T) {
		t.Parallel()
		c, control := pseudoEditorRig(t, nil)
		c.ents.schemas = nil
		body := c.do("GET", "/admin/entities", "owner-token", nil, nil).Body.String()
		wantOwn(t, body, control, "Choose a type")
	})

	t.Run("unpublish confirm", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) { c.a.deps.Content.EntryRefs = usageCounts(map[int]int{11: 2}) })
		body := c.do("GET", "/admin/entities?type=service&status=published", "owner-token", nil, nil).Body.String()
		if want := " " + escaped("Unpublishing removes it from those pages."); !strings.Contains(rowOf(t, body, "Alpha service"), want) {
			t.Errorf("missing the unpublish confirm tail %q", want)
		}
	})
}

func TestEntityBulkFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	flash := func(t *testing.T, c *contentRig, token string, form url.Values) Flash {
		t.Helper()
		return saveFlashOf(t, c.do("POST", "/admin/entities/bulk", token, form, nil))
	}
	ids := func(n ...int) []string {
		var out []string
		for _, i := range n {
			out = append(out, fid(i).String())
		}
		return out
	}
	n := func(k int) i18n.Arg { return i18n.N(k) }

	t.Run("refusals", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		if f := flash(t, c, "owner-token", url.Values{"action": {"publish"}}); f.Message != P("Select at least one entity first.") || f.Kind != "error" {
			t.Errorf("none = %+v", f)
		}
		many := make([]string, 101)
		for i := range many {
			many[i] = fid(11).String()
		}
		if f := flash(t, c, "owner-token", url.Values{"action": {"publish"}, "id": many}); f.Message != P("Select at most 100 entities at a time.") {
			t.Errorf("max = %+v", f)
		}
		if f := flash(t, c, "owner-token", url.Values{"action": {"nope"}, "id": ids(11)}); f.Message != P("Choose an action for the selected entities.") {
			t.Errorf("choose = %+v", f)
		}
	})

	t.Run("confirm pages", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) { c.a.deps.Content.EntryRefs = usageCounts(map[int]int{11: 2}) })
		page := func(action string, id ...int) string {
			return c.do("POST", "/admin/entities/bulk", "owner-token", url.Values{"action": {action}, "id": ids(id...)}, nil).Body.String()
		}
		two := page("delete", 12, 13)
		for _, want := range []string{
			i18n.Format(P("Delete {n} entities?"), n(2)),
			i18n.Format(P("{n} entities and their version history will be deleted. This cannot be undone."), n(2)),
			i18n.Format(P("Delete {n} entities"), n(2)),
		} {
			if !strings.Contains(two, template.HTMLEscapeString(want)) {
				t.Errorf("missing %q", want)
			}
		}
		one := page("delete", 12)
		for _, want := range []string{
			i18n.Format(P("Delete {n} entity?"), n(1)),
			i18n.Format(P("{n} entity and its version history will be deleted. This cannot be undone."), n(1)),
			i18n.Format(P("Delete {n} entity"), n(1)),
		} {
			if !strings.Contains(one, template.HTMLEscapeString(want)) {
				t.Errorf("missing %q", want)
			}
		}
		// a used entry asks before it leaves the live pages
		draft := page("draft", 11, 12)
		for _, want := range []string{i18n.Format(P("Move to draft {n} entities?"), n(2)), P("This removes them from those pages.")} {
			if !strings.Contains(draft, template.HTMLEscapeString(want)) {
				t.Errorf("missing %q", want)
			}
		}
		wantAt(t, draft, `>`, "Move to draft", "<")
		archive := page("archive", 11)
		for _, want := range []string{i18n.Format(P("Archive {n} entity?"), n(1)), P("This removes them from those pages.")} {
			if !strings.Contains(archive, template.HTMLEscapeString(want)) {
				t.Errorf("missing %q", want)
			}
		}
	})

	t.Run("results", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) {
			c.ents.addEntity(20, c.service, "Fresh", "untitled-abc", entity.StatusDraft, `{"summary":"x"}`, t0)
		})
		cases := []struct {
			name, action string
			ids          []string
			want         string
			kind         string
		}{
			{"published", "publish", ids(12, 13), i18n.Format(P("{n} entities published."), n(2)), "success"},
			{"published one", "publish", ids(12), i18n.Format(P("{n} entity published."), n(1)), "success"},
			{"draft", "draft", ids(11), i18n.Format(P("{n} entity moved to draft."), n(1)), "success"},
			{"archived", "archive", ids(11, 12), i18n.Format(P("{n} entities archived."), n(2)), "success"},
			{"generated address", "publish", ids(20), i18n.Format(P("{n} entities published."), n(0)) + " " +
				i18n.Format(P("{n} could not be changed: {reason}"), n(1), i18n.A("reason", P("Change the generated address (untitled-...) under Details before publishing."))), "error"},
		}
		for _, tc := range cases {
			f := flash(t, c, "owner-token", url.Values{"action": {tc.action}, "id": tc.ids})
			if f.Message != tc.want || f.Kind != tc.kind {
				t.Errorf("%s = %+v, want %s %q", tc.name, f, tc.kind, tc.want)
			}
		}
		f := flash(t, c, "owner-token", url.Values{"action": {"delete"}, "confirmed": {"1"}, "id": ids(13)})
		if want := i18n.Format(P("{n} entity deleted."), n(1)); f.Message != want {
			t.Errorf("delete = %q, want %q", f.Message, want)
		}
	})

	t.Run("skipped and sent", func(t *testing.T) {
		t.Parallel()
		c, us := newRolesRig(t)
		pseudoDefault(t, c.rig)
		own := c.entityBy(us[user.RoleAuthor], entity.StatusDraft)
		other := c.entityBy(us[user.RoleReviewer], entity.StatusDraft)
		tok := c.freshToken(us[user.RoleAuthor].ID)
		f := flash(t, c, tok, url.Values{"action": {"publish"}, "id": {own.ID.String(), other.ID.String()}})
		if want := i18n.Format(P("{n} entity published."), n(1)) + " " + i18n.Format(P("{n} entry was skipped: you cannot change them."), n(1)); f.Message != want {
			t.Errorf("flash = %q, want %q", f.Message, want)
		}

		rc, rus, held := newReviewEditorRig(t, &fakeReviewFlow{held: true})
		pseudoDefault(t, rc.rig)
		*held = true
		author := rus[user.RoleAuthor]
		e1, e2 := rc.entityBy(author, entity.StatusDraft), rc.entityBy(author, entity.StatusDraft)
		f = flash(t, rc, rc.freshToken(author.ID), url.Values{"action": {"publish"}, "id": {e1.ID.String(), e2.ID.String()}})
		if want := i18n.Format(P("{n} entries were sent for review."), n(2)); f.Message != want {
			t.Errorf("flash = %q, want %q", f.Message, want)
		}
	})

	t.Run("create drafts", func(t *testing.T) {
		t.Parallel()
		c, cp := bulkCopyRig(t, "en", "pt-BR")
		pseudoDefault(t, c.rig)
		control := c.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
		wantOwn(t, c.do("GET", "/admin/entities", "owner-token", nil, nil).Body.String(), control, "Create drafts in", "Language for the drafts")

		copyFlash := func(form ...string) Flash {
			return flash(t, c, "owner-token", url.Values{"action": {"copy"}, "locale": {"pt-BR"}, "id": form})
		}
		tag := i18n.A("tag", "pt-BR")
		if f := copyFlash(ids(11)...); f.Message != i18n.Format(P("{n} draft created in {tag}."), n(1), tag) || f.Kind != "success" {
			t.Errorf("created = %+v", f)
		}
		if f := copyFlash(ids(11, 12)...); f.Message != i18n.Format(P("{n} drafts created in {tag}."), n(2), tag) {
			t.Errorf("created two = %+v", f)
		}
		cp.errFor[fid(12)] = entity.ErrLocaleTaken
		if f := copyFlash(ids(11, 12, 13)...); f.Message != i18n.Format(P("{n} drafts created in {tag}, {skipped} skipped (already has a copy, or cannot be copied)."), n(2), tag, i18n.A("skipped", "1")) {
			t.Errorf("skipped = %+v", f)
		}
		if f := copyFlash(ids(11, 12)...); f.Message != i18n.Format(P("{n} draft created in {tag}, {skipped} skipped (already has a copy, or cannot be copied)."), n(1), tag, i18n.A("skipped", "1")) {
			t.Errorf("skipped one = %+v", f)
		}
		if f := copyFlash(append(ids(11), "nope")...); f.Message != i18n.Format(P("{n} draft created in {tag}."), n(1), tag)+" "+i18n.Format(P("{n} failed."), n(1)) || f.Kind != "error" {
			t.Errorf("failed = %+v", f)
		}
		cp.errFor[fid(13)] = errors.New("boom")
		want := i18n.Format(P("{n} draft created in {tag}."), n(1), tag) + " " + i18n.Format(P("{n} failed: {reason}"), n(1), i18n.A("reason", P("something went wrong.")))
		if f := copyFlash(ids(11, 13)...); f.Message != want {
			t.Errorf("failed with a reason = %+v, want %q", f, want)
		}
		delete(cp.errFor, fid(13))
		// nothing copied
		cp.errFor[fid(11)] = entity.ErrLocaleTaken
		for _, tc := range []struct {
			name string
			ids  []string
			want string
		}{
			{"one taken", ids(11), i18n.Format(P("Nothing copied: the entry already has a {tag} copy."), tag)},
			{"all taken", ids(11, 12), i18n.Format(P("Nothing copied: all {n} already have a {tag} copy."), n(2), tag)},
		} {
			if f := copyFlash(tc.ids...); f.Message != tc.want || f.Kind != "warning" {
				t.Errorf("%s = %+v, want %q", tc.name, f, tc.want)
			}
		}
		cp.errFor[fid(12)] = entity.ErrCopyUnsupported
		if f := copyFlash(ids(11, 12)...); f.Message != i18n.Format(P("Nothing copied: {n} already have a {tag} copy or cannot be copied."), n(2), tag) {
			t.Errorf("mixed = %+v", f)
		}
		if got, want := nothingCopied(c.a.ctxLocalizer(t.Context()), 0, 0, "pt-BR", msgEntitiesCopyNoneOne), P("Nothing copied: no pages were selected."); got != want {
			t.Errorf("none = %q, want %q", got, want)
		}
	})

	t.Run("singular count", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		body := c.do("GET", "/admin/entities?q=Alpha", "owner-token", nil, nil).Body.String()
		if want := i18n.Format(P("{n} entity"), n(1)); !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	})
}

func TestEntityBulkConfirmForms(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	deleteButton := func(body string) string {
		i := strings.Index(body, "data-hm-bulk-confirm")
		if i < 0 {
			t.Fatal("the list has no bulk delete button")
		}
		start := strings.LastIndex(body[:i], "<button")
		end := i + strings.Index(body[i:], ">")
		return body[start:end]
	}

	t.Run("pack", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		btn := deleteButton(c.do("GET", "/admin/entities", "owner-token", nil, nil).Body.String())
		m := regexp.MustCompile(` data-hm-t="([^"]*)"`).FindStringSubmatch(btn)
		if m == nil {
			t.Fatalf("no data-hm-t on %s", btn)
		}
		var forms map[string]string
		if err := jsonx.Unmarshal([]byte(html.UnescapeString(m[1])), &forms, jsonx.StoredLoose); err != nil {
			t.Fatal(err)
		}
		for id, en := range map[string]string{
			"admin.entities.bulk_delete_confirm":     "Delete {n} selected entities? This cannot be undone.",
			"admin.entities.bulk_delete_confirm:one": "Delete {n} selected entity? This cannot be undone.",
		} {
			if forms[id] != P(en) {
				t.Errorf("%s = %q, want %q", id, forms[id], P(en))
			}
		}
	})

	t.Run("english", func(t *testing.T) {
		t.Parallel()
		c := newContentRig(t)
		btn := deleteButton(c.do("GET", "/admin/entities", "owner-token", nil, nil).Body.String())
		if strings.Contains(btn, "data-hm-t=") {
			t.Errorf("English button carries data-hm-t: %s", btn)
		}
		if !strings.Contains(btn, `data-hm-bulk-confirm="Delete {n} selected entities? This cannot be undone."`) {
			t.Errorf("English confirm text changed: %s", btn)
		}
		if got := adminTrScript(adminEnglish(), "admin.entities.bulk_delete_confirm"); got != "" {
			t.Errorf("adminTrScript(English) = %q", got)
		}
	})
}
