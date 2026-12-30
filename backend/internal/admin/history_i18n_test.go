package admin

import (
	"context"
	"html/template"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestHistoryFollowsUserLanguage(t *testing.T) {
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
	pseudoDefault(t, g)
	h.page = history.TimelinePage{Changes: []history.Change{
		{Kind: history.KindEntityPublished, Verb: history.VerbChanged, At: time.Date(2026, 3, 14, 9, 30, 0, 0, time.UTC), Label: "About us", ObjectID: about.ID.String(), Count: 1, Actor: &g.owner.ID},
		{Kind: history.KindMenuItem, Verb: history.VerbAdded, At: time.Date(2026, 3, 13, 16, 0, 0, 0, time.UTC), Label: "Contact", Count: 3},
	}}

	body := g.do("GET", "/admin/history", "owner-token", nil, nil).Body.String()
	wantAll(t, body, "Every published change to the site, newest first. Open the site as it was at any of them.",
		"When", "Change", "By", "All kinds", "View site here", "Not recorded")
	updated := i18n.Format(i18ntest.Pseudo(`Entry "{name}" updated`), i18n.A("name", "About us"))
	if !strings.Contains(body, template.HTMLEscapeString(updated)) {
		t.Errorf("missing pseudo change sentence %q", updated)
	}
	more := i18n.Format(i18ntest.Pseudo("{change} and {n} more"), i18n.A("change", i18n.Format(i18ntest.Pseudo(`{kind} "{name}" added`),
		i18n.A("kind", i18ntest.Pseudo("Menu item")), i18n.A("name", "Contact"))), i18n.N(2))
	if !strings.Contains(body, template.HTMLEscapeString(more)) {
		t.Errorf("missing pseudo and-more sentence %q", more)
	}
	starts := i18n.Format(i18ntest.Pseudo("History starts on {date}. Earlier changes were not recorded."), i18n.A("date", "5 Jan 2026"))
	if !strings.Contains(body, starts) {
		t.Errorf("missing pseudo start line %q", starts)
	}
}

func TestViewOnDateFollowsUserLanguage(t *testing.T) {
	g := newRig(t, func(d *Deps) { d.AsOfLink = fakeAsOfLink })
	g.a.deps.Site.(*fakeSite).cfg.Timezone = "Europe/Paris"
	pseudoDefault(t, g)

	body := g.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	wantAll(t, body, "View site on a date", "View the public site as it was on", "Date", "Time", "Cancel", "Open in new tab")
	zone := i18n.Format(i18ntest.Pseudo("Times are in {zone}. Leave empty for the end of the day."), i18n.A("zone", "Europe/Paris"))
	if !strings.Contains(body, zone) {
		t.Errorf("missing pseudo zone help %q", zone)
	}
}
