package admin

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/urlpattern"
)

func TestOrderFollowsUserLanguage(t *testing.T) {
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
	depth := i18n.N(urlpattern.MaxPathDepth)

	t.Run("nested page", func(t *testing.T) {
		t.Parallel()
		c := newContentRig(t)
		pseudoDefault(t, c.rig)
		// a chain to the depth limit: its last entry cannot be indented again
		var parent *entity.Entity
		for i := 0; i < urlpattern.MaxPathDepth; i++ {
			e := c.ents.addEntity(70+i, c.service, fmt.Sprintf("Level %d", i+1), fmt.Sprintf("level-%d", i+1), entity.StatusPublished, `{"summary":"x"}`, t0.Add(time.Duration(i)*time.Minute))
			if parent != nil {
				e.ParentID = &parent.ID
			}
			parent = e
		}
		zeta := c.ents.addEntity(80, c.service, "Zeta sibling", "zeta-sibling", entity.StatusPublished, `{"summary":"x"}`, t0.Add(time.Hour))
		zeta.ParentID = &c.ents.ents[fid(76)].ID
		body := c.get(t, "owner-token", "/admin/entities/order?type=service", "")
		want(t, body,
			"<title>"+escaped("Reorder {types}", i18n.A("types", "Services"))+" · ",
			escaped("Use the buttons to move an entry up, down, in under the one above or out to its parent's level."),
			`<p class="hm-muted">`+escaped("Depth limit: {n} levels in the URL. Indent is disabled where it would pass the limit.", depth)+`</p>`,
			escaped("Moving a published entry to another parent (Indent or Outdent) changes its URL; a redirect from the old address is added, as when an editor saves the change."),
			escaped("Order of {types}", i18n.A("types", "Services")),
			`<span>`+P("Back to the list")+`</span>`)
		wantAt(t, body, `<th scope="col" class="hm-col-title">`, "Name", "</th>")
		wantAt(t, body, `<th scope="col">`, "Status", "</th>")
		row := body[strings.Index(body, `id="row-`+fid(80).String()+`"`):]
		row = row[:strings.Index(row, "</tr>")]
		wantAt(t, row, `<span>`, "Down", `</span>`)
		wantAt(t, row, `<span>`, "Outdent", `</span>`)
		want(t, row, `aria-label="`+escaped("Move {name} out to its parent's level", i18n.A("name", "Zeta sibling"))+`"`,
			`title="`+escaped("Moving in would pass the depth limit of {n} levels in the URL.", depth)+`"`,
			`aria-label="`+escaped("Move {name} in under the entry above", i18n.A("name", "Zeta sibling"))+`"`)
		// the disabled reason's id has no space, and the button names it
		id := `why-` + fid(80).String() + `-Indent`
		want(t, row, `aria-describedby="`+id+`"`, `id="`+id+`"`)
		// the only child of the first entry has no sibling above
		top := body[strings.Index(body, `id="row-`+fid(71).String()+`"`):]
		top = top[:strings.Index(top, "</tr>")]
		want(t, top, `title="`+escaped("There is no entry above at the same level to move under.")+`"`,
			`title="`+escaped("Already first among its siblings.")+`"`)
	})

	t.Run("empty and unknown", func(t *testing.T) {
		t.Parallel()
		c := newContentRig(t)
		pseudoDefault(t, c.rig)
		c.ents.addSchema(31, "Gadget", "gadget", `{"type":"object","properties":{}}`, `{"url_pattern":"/gadgets/{slug}"}`, true)
		body := c.get(t, "owner-token", "/admin/entities/order?type=gadget", "")
		wantAt(t, body, `>`, "Nothing to order yet", "<")
		wantAt(t, body, `>`, "Create an entry first.", "<")
		body = c.get(t, "owner-token", "/admin/entities/order?type=page", "")
		wantAt(t, body, `>`, "Use the buttons to move an entry up or down among its siblings.", "<")
		rec := c.do("GET", "/admin/entities/order?type=nope", "owner-token", nil, nil)
		if rec.Code != 404 {
			t.Fatalf("unknown type = %d", rec.Code)
		}
		want(t, rec.Body.String(), P("Entity type not found"), P("That entity type does not exist or was deleted."), P("Back to entities"))
	})

	t.Run("move flashes", func(t *testing.T) {
		t.Parallel()
		c := newContentRig(t)
		pseudoDefault(t, c.rig)
		c.ents.addEntity(60, c.service, "Alpha", "alpha", entity.StatusPublished, `{"summary":"x"}`, t0)
		b := c.ents.addEntity(61, c.service, "Beta", "beta", entity.StatusPublished, `{"summary":"x"}`, t0.Add(time.Hour))
		move := func(op string) string {
			return flashText(t, c.post("/admin/entities/"+b.ID.String()+"/move", url.Values{"op": {op}}))
		}
		pos := func(p, total string) []i18n.Arg {
			return []i18n.Arg{i18n.A("name", "Beta"), i18n.A("pos", p), i18n.A("total", total)}
		}
		if got, w := move("up"), i18n.Format(P("{name} moved to position {pos} of {total}."), pos("2", "6")...); got != w {
			t.Errorf("up flash = %q, want %q", got, w)
		}
		if got, w := move("down"), i18n.Format(P("{name} moved to position {pos} of {total}."), pos("4", "6")...); got != w {
			t.Errorf("down flash = %q, want %q", got, w)
		}
		if got, w := move("indent"), i18n.Format(P("{name} moved to position {pos} of {total} at its new level."), pos("1", "6")...); got != w {
			t.Errorf("indent flash = %q, want %q", got, w)
		}
		if got, w := move("outdent"), i18n.Format(P("{name} moved to position {pos} of {total} at its new level."), pos("3", "6")...); got != w {
			t.Errorf("outdent flash = %q, want %q", got, w)
		}
		if got, w := move("outdent"), i18n.Format(P("{name} cannot move that way."), i18n.A("name", "Beta")); got != w {
			t.Errorf("refused flash = %q, want %q", got, w)
		}
	})

	t.Run("scripted failure", func(t *testing.T) {
		t.Parallel()
		c := newContentRig(t)
		pseudoDefault(t, c.rig)
		c.ents.addEntity(60, c.service, "Alpha", "alpha", entity.StatusPublished, `{"summary":"x"}`, t0)
		b := c.ents.addEntity(61, c.service, "Beta", "beta", entity.StatusPublished, `{"summary":"x"}`, t0)
		c.ents.moveErr = entity.ErrInvalidDoc
		rec := c.do("POST", "/admin/entities/"+b.ID.String()+"/move", "owner-token", url.Values{"position": {"1"}}, map[string]string{"Accept": "application/json"})
		w := i18n.Format(P("“{name}” was not moved: {reason}"), i18n.A("name", "Beta"), i18n.A("reason", sentence(entity.ErrInvalidDoc.Error())))
		if rec.Code != 422 || strings.TrimSpace(rec.Body.String()) != w {
			t.Errorf("failure = %d %q, want %q", rec.Code, rec.Body, w)
		}
	})

	t.Run("term list", func(t *testing.T) {
		t.Parallel()
		c := newContentRig(t)
		pseudoDefault(t, c.rig)
		body := c.get(t, "owner-token", "/admin/settings/taxonomies?kind=category", "")
		want(t, body, `aria-label="`+escaped("Move {name} in under the term above", i18n.A("name", "Press"))+`"`,
			escaped("There is no term above at the same level to move under."))
		wantAt(t, body, `<span>`, "Indent", `</span>`)
		if strings.Contains(body, P("There is no entry above at the same level to move under.")) {
			t.Error("the term list says entry")
		}
	})
}

func TestOrderStatusFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	c := newContentRig(t)
	pseudoDefault(t, c.rig)
	for i, st := range []entity.EntityStatus{entity.StatusDraft, entity.StatusPublished, entity.StatusScheduled, entity.StatusArchived} {
		c.ents.addEntity(90+i, c.service, "Status "+string(st), "status-"+string(st), st, `{"summary":"x"}`, t0.Add(time.Duration(i)*time.Minute))
	}
	body := c.get(t, "owner-token", "/admin/entities/order?type=service", "")
	for i, st := range []string{"draft", "published", "scheduled", "archived"} {
		row := body[strings.Index(body, `id="row-`+fid(90+i).String()+`"`):]
		row = row[:strings.Index(row, "</tr>")]
		wantAt(t, row, `<td data-label="`+i18ntest.Pseudo("Status")+`">`, st, `</td>`)
	}
	if got := orderStatusText(adminEnglish(), "published"); got != "published" {
		t.Errorf("English status = %q, want it lower case as before", got)
	}
	if got := orderStatusText(adminEnglish(), "unlisted"); got != "unlisted" {
		t.Errorf("unknown status = %q, want it passed through", got)
	}
}
