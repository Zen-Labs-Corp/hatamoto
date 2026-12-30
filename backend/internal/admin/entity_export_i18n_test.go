package admin

import (
	"encoding/csv"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestExportFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	want := func(t *testing.T, body string, texts ...string) {
		t.Helper()
		for _, s := range texts {
			if !strings.Contains(body, s) {
				t.Errorf("missing %q", s)
			}
		}
	}

	t.Run("chooser", func(t *testing.T) {
		t.Parallel()
		c := newContentRig(t)
		pseudoDefault(t, c.rig)
		c.ents.addSchema(33, "Landing", "landing", `{"type":"object","properties":{"headline":{"type":"string"},"page_doc":{"type":"object"}}}`, `{}`, false)
		body := c.get(t, "owner-token", "/admin/entities/export?type=landing", "")
		want(t, body,
			"<title>"+escaped("Export {types} as CSV", i18n.A("types", "Landings"))+" · ",
			escaped("Choose the columns. The file opens in a spreadsheet and can be imported again."),
			escaped("A column named attr:name is an attribute of the entry. Lists are joined with a vertical bar."),
			`<legend class="hm-field__label">`+P("Columns to include")+`</legend>`,
			escaped("{path} (JSON, builder tree)", i18n.A("path", "page_doc")))
		wantAt(t, body, `<h2 class="hm-card__title" id="export-columns-title">`, "Columns", `</h2>`)
		wantAt(t, body, `>`, "Which entries", "<")
		wantAt(t, body, `>`, "Download CSV", "<")
		wantAt(t, body, `<span>`, "Back to the list", "</span>")
		for _, en := range []string{"All statuses", "Draft", "Published", "Scheduled", "Archived"} {
			wantAt(t, body, `<span>`, en, `</span>`)
		}
		// fixed column chips, and an attribute column that stays its path
		for _, en := range []string{"Key", "Name", "Slug", "Status", "Published at", "Locale", "Parent key", "Order (not imported)", "ID (not imported)"} {
			wantAt(t, body, `<span>`, en, `</span>`)
		}
		want(t, body, `<span>headline</span>`)
	})

	t.Run("refusals", func(t *testing.T) {
		t.Parallel()
		c := newContentRig(t)
		pseudoDefault(t, c.rig)
		body := c.do("GET", "/admin/entities/export.csv?type=recipe", "owner-token", nil, nil).Body.String()
		want(t, body, P("Choose the columns"), P("Choose at least one column."), P("Back to the export"))
		body = c.do("GET", "/admin/entities/export.csv?type=recipe&col=name&status=weird", "owner-token", nil, nil).Body.String()
		want(t, body, P("Unknown status"), P("That status does not exist."))
		rec := c.do("GET", "/admin/entities/export?type=nope", "owner-token", nil, nil)
		if rec.Code != 404 {
			t.Fatalf("unknown type = %d", rec.Code)
		}
		want(t, rec.Body.String(), P("Entity type not found"))
	})

	t.Run("csv bytes do not change", func(t *testing.T) {
		t.Parallel()
		get := func(c *contentRig) string {
			c.ents.addEntity(21, c.recipe, "Pie", "pie", entity.StatusDraft, `{"minutes":30}`, t0)
			q := url.Values{"type": {"recipe"}, "col": {"key", "name", "published_at", "attr:minutes"}}
			rec := c.do("GET", "/admin/entities/export.csv?"+q.Encode(), "owner-token", nil, nil)
			if rec.Code != 200 {
				t.Fatalf("export = %d", rec.Code)
			}
			if _, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(rec.Body.String(), "\xEF\xBB\xBF"))).ReadAll(); err != nil {
				t.Fatal(err)
			}
			return rec.Body.String()
		}
		english := get(newContentRig(t))
		c := newContentRig(t)
		pseudoDefault(t, c.rig)
		if got := get(c); got != english {
			t.Errorf("CSV differs with a pack:\n%q\n%q", got, english)
		}
	})
}
