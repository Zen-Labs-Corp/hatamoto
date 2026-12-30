package admin

import (
	"fmt"
	"html/template"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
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
