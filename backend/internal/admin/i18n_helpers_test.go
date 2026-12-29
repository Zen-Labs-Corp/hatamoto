package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func pseudoRig(t *testing.T) *rig {
	t.Helper()
	g := newRig(t, func(d *Deps) { d.AdminLanguages = shippedLanguages(t) })
	g.owner.Language = ptr(i18ntest.PseudoTag)
	return g
}

func TestErrorPageFollowsAdminLanguage(t *testing.T) {
	body := pseudoRig(t).do("GET", "/admin/nope", "owner-token", nil, nil)
	if body.Code != 404 {
		t.Fatalf("status %d", body.Code)
	}
	for _, id := range []string{"Page not found", "Back to the admin"} {
		if !strings.Contains(body.Body.String(), i18ntest.Pseudo(id)) {
			t.Errorf("missing pseudo %q", id)
		}
	}
	en := newRig(t).do("GET", "/admin/nope", "owner-token", nil, nil).Body.String()
	if !strings.Contains(en, "Page not found") || !strings.Contains(en, "Back to the admin") {
		t.Error("English view lost its text")
	}
}

func TestFlashTAndHTTPErrorTResolveInRequestLanguage(t *testing.T) {
	g := pseudoRig(t)
	r := httptest.NewRequest("GET", "/admin/x", nil)
	r = r.WithContext(context.WithValue(r.Context(), userKey, &CurrentUser{Language: i18ntest.PseudoTag}))
	w := httptest.NewRecorder()
	g.a.flashT(w, r, "success", msgErrNotFound)

	r2 := httptest.NewRequest("GET", "/admin/y", nil)
	for _, c := range w.Result().Cookies() {
		r2.AddCookie(c)
	}
	f := g.a.takeFlash(httptest.NewRecorder(), r2)
	if f == nil || f.Message != i18ntest.Pseudo("Page not found") {
		t.Fatalf("flash = %+v", f)
	}

	w = httptest.NewRecorder()
	g.a.httpErrorT(w, r, http.StatusInternalServerError, msgErrInternal)
	if w.Code != 500 || !strings.Contains(w.Body.String(), i18ntest.Pseudo("internal error")) {
		t.Errorf("httpErrorT = %d %q", w.Code, w.Body.String())
	}
}

func TestRequestLocalizerFallsBackToEnglish(t *testing.T) {
	r := httptest.NewRequest("GET", "/admin/x", nil)
	if got := newRig(t).a.T(r, msgErrNotFound); got != "Page not found" {
		t.Errorf("no dep: %q", got)
	}
	g := newRig(t, func(d *Deps) { d.AdminLanguages = shippedLanguages(t); d.Site = nil })
	if got := g.a.T(r, msgErrNotFound); got != "Page not found" {
		t.Errorf("no site: %q", got)
	}
}
