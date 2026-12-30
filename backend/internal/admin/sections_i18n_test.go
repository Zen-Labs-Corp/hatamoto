package admin

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"encoding/json/jsontext"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/sectiontemplate"
)

func TestSectionTemplatesFollowUserLanguage(t *testing.T) {
	fs := &fakeSections{m: map[uuid.UUID]*sectiontemplate.SectionTemplate{}}
	tmpl := &sectiontemplate.SectionTemplate{ID: uuid.New(), Name: "Hero with CTA", SectionType: "hero", Content: jsontext.Value(`{"heading":"Hi"}`), Tags: []string{"landing"}, UsageCount: 3, UpdatedAt: time.Now()}
	fs.m[tmpl.ID] = tmpl
	g := newRig(t, func(d *Deps) { d.Growth.Sections = fs })
	pseudoDefault(t, g)

	list := g.do("GET", "/admin/theme/templates", "owner-token", nil, nil).Body.String()
	wantAll(t, list, "Times used", "Search templates", "Edit")

	u := "/admin/theme/templates/" + tmpl.ID.String()
	edit := g.do("GET", u, "owner-token", nil, nil).Body.String()
	wantAll(t, edit, "Separate tags with commas.", "Save template", "Saved content", "Delete template")
	if want := i18n.Format(i18ntest.Pseudo("used {n} times"), i18n.N(3)); !strings.Contains(edit, want) {
		t.Errorf("missing pseudo plural %q", want)
	}
	fs.m[tmpl.ID].UsageCount = 1
	if want := i18n.Format(i18ntest.Pseudo("used {n} time"), i18n.N(1)); !strings.Contains(g.do("GET", u, "owner-token", nil, nil).Body.String(), want) {
		t.Errorf("missing pseudo singular %q", want)
	}

	rec := g.do("POST", u, "owner-token", url.Values{"name": {""}}, nil)
	if rec.Code != 422 {
		t.Fatalf("blank name = %d", rec.Code)
	}
	wantAll(t, rec.Body.String(), "Enter a name")

	del := g.do("GET", u+"/delete", "owner-token", nil, nil).Body.String()
	if want := i18n.Format(i18ntest.Pseudo("Delete the section template {name}?"), i18n.A("name", "Hero with CTA")); !strings.Contains(del, want) {
		t.Errorf("missing pseudo delete title %q", want)
	}
}
