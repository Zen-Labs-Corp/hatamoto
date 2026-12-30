package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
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
