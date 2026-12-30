package admin

import (
	"context"
	"errors"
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

func TestErrorBackT(t *testing.T) {
	g := pseudoRig(t)
	pr := httptest.NewRequest("GET", "/admin/x", nil)
	pr = pr.WithContext(context.WithValue(pr.Context(), userKey, &CurrentUser{Language: i18ntest.PseudoTag}))
	w := httptest.NewRecorder()
	g.a.errorBackT(w, pr, http.StatusNotFound, msgErrNotFound, msgErrNoAddress, "/admin/entities", msgErrBackAdmin)
	body := w.Body.String()
	if w.Code != 404 {
		t.Fatalf("status %d", w.Code)
	}
	for _, s := range []string{"Page not found", "That address does not exist in the admin.", "Back to the admin"} {
		if !strings.Contains(body, i18ntest.Pseudo(s)) {
			t.Errorf("missing pseudo %q", s)
		}
	}

	en := newRig(t)
	r := httptest.NewRequest("GET", "/admin/x", nil)
	w = httptest.NewRecorder()
	en.a.errorBackT(w, r, http.StatusNotFound, msgErrNotFound, msgErrNoAddress, "/admin/entities", msgErrBackAdmin)
	for _, s := range []string{"Page not found", "That address does not exist in the admin.", "Go to sign in"} {
		if !strings.Contains(w.Body.String(), s) {
			t.Errorf("English lost %q", s)
		}
	}
}

func TestServerErrorT(t *testing.T) {
	g := pseudoRig(t)
	r := httptest.NewRequest("GET", "/admin/x", nil)
	r = r.WithContext(context.WithValue(r.Context(), userKey, &CurrentUser{Language: i18ntest.PseudoTag}))
	w := httptest.NewRecorder()
	g.a.serverErrorT(w, r, msgErrNoAddress, errors.New("boom"))
	if w.Code != 500 || !strings.Contains(w.Body.String(), i18ntest.Pseudo("That address does not exist in the admin.")) {
		t.Errorf("serverErrorT = %d %q", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	newRig(t).a.serverErrorT(w, httptest.NewRequest("GET", "/admin/x", nil), msgErrNoAddress, errors.New("boom"))
	if w.Code != 500 || !strings.Contains(w.Body.String(), "Something went wrong") {
		t.Errorf("English serverErrorT = %d %q", w.Code, w.Body.String())
	}
}

func TestUnavailableT(t *testing.T) {
	g := pseudoRig(t)
	r := httptest.NewRequest("GET", "/admin/x", nil)
	r = r.WithContext(context.WithValue(r.Context(), userKey, &CurrentUser{Language: i18ntest.PseudoTag}))
	w := httptest.NewRecorder()
	g.a.unavailableT(w, r, msgErrNoAddress)
	if w.Code != 503 || !strings.Contains(w.Body.String(), i18ntest.Pseudo("Not available")) {
		t.Errorf("unavailableT = %d %q", w.Code, w.Body.String())
	}
}

func TestForbiddenFollowsAdminLanguage(t *testing.T) {
	g := pseudoRig(t)
	r := httptest.NewRequest("GET", "/admin/x", nil)
	r = r.WithContext(context.WithValue(r.Context(), userKey, &CurrentUser{Language: i18ntest.PseudoTag}))
	w := httptest.NewRecorder()
	g.a.forbidden(w, r)
	if w.Code != 403 || !strings.Contains(w.Body.String(), i18ntest.Pseudo("Your role does not have access to this page.")) {
		t.Errorf("forbidden = %d %q", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	newRig(t).a.forbidden(w, httptest.NewRequest("GET", "/admin/x", nil))
	if !strings.Contains(w.Body.String(), "Your role does not have access to this page.") {
		t.Error("English lost its text")
	}
}
