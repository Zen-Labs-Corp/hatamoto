package admin

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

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
