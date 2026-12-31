package admin

import (
	"context"
	"html/template"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/overview"
)

// dashPseudo is the dashboard rig with the owner reading the admin in the pseudo language.
func dashPseudo(t *testing.T) *dashRig {
	t.Helper()
	g := newDashRig(t)
	g.a.deps.AdminLanguages = shippedLanguages(t)
	g.owner.Language = ptr(i18ntest.PseudoTag)
	return g
}

func TestGardenMarkFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g := dashPseudo(t)
	g.a.deps.Overview = newFakeOverviewMarks()
	post := func(key, do string) *httptest.ResponseRecorder {
		return g.do("POST", "/admin/overview/mark", "owner-token", url.Values{"key": {key}, "do": {do}}, nil)
	}

	rec := post("forms:new", "bogus")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), i18ntest.Pseudo("unknown action")) {
		t.Errorf("unknown action: %d %q", rec.Code, rec.Body.String())
	}
	rec = post("forms:new", "snooze")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), i18ntest.Pseudo("not available for this item")) {
		t.Errorf("snooze a tick item: %d %q", rec.Code, rec.Body.String())
	}

	rec = post("forms:gone", "done")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("gone item: status %d, want 303", rec.Code)
	}
	r := httptest.NewRequest("GET", "/admin", nil)
	for _, c := range rec.Result().Cookies() {
		r.AddCookie(c)
	}
	f := g.a.takeFlash(httptest.NewRecorder(), r)
	if f == nil || f.Message != i18ntest.Pseudo("That item is no longer there.") {
		t.Errorf("flash = %+v, want the pseudo text", f)
	}

	g.a.deps.Overview = nil
	rec = post("forms:new", "done")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), i18ntest.Pseudo("Overview is not available on this server.")) {
		t.Errorf("no store: %d %q", rec.Code, rec.Body.String())
	}
}

func TestDashboardHealthFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g := dashPseudo(t)
	body := g.do("GET", "/admin/?view=health", "owner-token", nil, nil).Body.String()
	wantAll(t, body, "Site health", "Delivery", "Spam filter", "Inbox", "Health", "Overview view")
	if want := i18n.Format(i18ntest.Pseudo("{n} caught this week"), i18n.N(0)); !strings.Contains(body, want) {
		t.Errorf("missing the spam value %q in:\n%s", want, firstLines(body, 12))
	}
}

func TestHealthValueStaysEnglish(t *testing.T) {
	t.Parallel()

	pseudo := (&Admin{deps: Deps{AdminLanguages: shippedLanguages(t)}}).adminLocalizerFor(context.Background(), nil, i18ntest.PseudoTag)
	c := &healthCheck{}
	c.set(healthWarn, says(msgHealthDeliveryOff))
	if c.Value != "Delivery is off" {
		t.Errorf("Value = %q, want the English text", c.Value)
	}
	if got, want := c.shown(pseudo), i18ntest.Pseudo("Delivery is off"); got != want {
		t.Errorf("shown = %q, want %q", got, want)
	}
	if got := (&healthCheck{Value: "6.0 GB"}).shown(pseudo); got != "6.0 GB" {
		t.Errorf("a data value changed: %q", got)
	}
}

func TestDashboardInboxFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g := dashPseudo(t)
	body := g.do("GET", "/admin/", "owner-token", nil, nil).Body.String()
	wantAll(t, body, "When you have a minute", "Dismiss 90 days", "Turn off for me", "Forms",
		"Each bud is something to look at. Tick it off, or fix the check, and it flowers.")
	title := i18n.Format(i18ntest.Pseudo("{n} new form submission"), i18n.N(1))
	tick := i18n.Format(i18ntest.Pseudo("Mark done: {title}"), i18n.A("title", title))
	for _, want := range []string{title, tick} {
		if !strings.Contains(body, template.HTMLEscapeString(want)) {
			t.Errorf("missing %q in:\n%s", want, firstLines(body, 12))
		}
	}
	first, _, _ := strings.Cut(strings.TrimSpace(*g.owner.Name), " ")
	var greetings []string
	for _, id := range []string{"Good morning", "Good afternoon", "Good evening"} {
		greetings = append(greetings, i18ntest.Pseudo(id), i18n.Format(i18ntest.Pseudo(id+", {name}"), i18n.A("name", first)))
	}
	if !slices.ContainsFunc(greetings, func(s string) bool { return strings.Contains(body, template.HTMLEscapeString(s)) }) {
		t.Errorf("no pseudo greeting among %q in:\n%s", greetings, firstLines(body, 12))
	}
}

func TestGardenMarkStoresEnglishTitle(t *testing.T) {
	t.Parallel()

	g := dashPseudo(t)
	marks := newFakeOverviewMarks()
	g.a.deps.Overview = marks
	if code := postMark(g, "owner-token", "forms:new", "dismiss"); code != http.StatusSeeOther {
		t.Fatalf("dismiss: status %d", code)
	}
	if m := marks.marks[g.owner.ID]["forms:new"]; m.State != overview.StateDismissed || m.Title != "1 new form submission" {
		t.Errorf("stored %+v, want the English title", m)
	}

	ctx, v, u := gardenAs(g.rig, "owner")
	pseudo := g.a.adminLocalizerFor(ctx, nil, i18ntest.PseudoTag)
	identity := func(l i18n.Localizer) map[string]string {
		out := map[string]string{}
		for _, it := range gardenAll(g.a.buildGarden(ctx, l, v, u, "inbox")) {
			out[it.Key] = it.Fingerprint
		}
		return out
	}
	en, ps := identity(adminEnglish()), identity(pseudo)
	if len(en) == 0 || !maps.Equal(en, ps) {
		t.Errorf("keys and fingerprints moved with the language:\nen %v\npseudo %v", en, ps)
	}
}

func TestDashboardKoanFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	g := newRig(t, func(d *Deps) {
		d.AdminLanguages = shippedLanguages(t)
		d.Growth.Forms, d.Growth.Redirects = newFakeForms(), newFakeRedirects()
		hidden := newFakeSite("Acme Site")
		hidden.cfg.ThemeExtra = []byte(`{"launch_checklist_hidden":true}`)
		d.Site = hidden
	})
	g.owner.Language = ptr(i18ntest.PseudoTag)
	body := g.do("GET", "/admin", "owner-token", nil, nil).Body.String()
	wantAll(t, body, "Nothing to tend")
	if !slices.ContainsFunc(gardenKoans, func(id string) bool {
		return strings.Contains(body, template.HTMLEscapeString(i18ntest.Pseudo(adminEnglish().T(id))))
	}) {
		t.Errorf("no pseudo koan in:\n%s", firstLines(body, 14))
	}
}
