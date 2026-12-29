package server

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/siteaccess"
)

func gateNL() i18n.Localizer {
	return i18n.NewResolver(i18n.Public(), i18n.Overrides{"nl": {
		"core.error.too_many":        "[nl] Too many",
		"core.error.bad_request":     "[nl] Bad",
		"core.access.wrong_password": "[nl] Wrong password",
	}}).For("nl")
}

func TestSiteAccessGateTextLocalized(t *testing.T) {
	x := newGateFixture(t)
	x.set.Mode = siteaccess.ModePassword
	l := gateNL()
	var paths []string
	x.gate.text = func(_ context.Context, p string) i18n.Localizer {
		paths = append(paths, p)
		return l
	}

	w := x.do("POST", siteaccess.SubmitPath, submitBody("nope"))
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "[nl] Wrong password") {
		t.Fatalf("wrong password: %d %q", w.Code, w.Body.String())
	}
	if !slices.Contains(paths, siteaccess.SubmitPath) {
		t.Errorf("sentence resolved for %q, want the request path", paths)
	}

	paths = nil
	big := url.Values{"password": {strings.Repeat("a", siteAccessMaxForm+1)}}.Encode()
	ref := func(r *http.Request) { r.Header.Set("Referer", "http://example.test/nl/x") }
	w = x.do("POST", siteaccess.SubmitPath, big, ref)
	if w.Code != http.StatusBadRequest || w.Body.String() != "[nl] Bad\n" {
		t.Fatalf("bad request: %d %q", w.Code, w.Body.String())
	}
	if !slices.Contains(paths, "/nl/x") {
		t.Errorf("plain body resolved for %q, want the Referer path", paths)
	}

	last := w
	for range 7 {
		last = x.do("POST", siteaccess.SubmitPath, submitBody("nope"))
	}
	if last.Code != http.StatusTooManyRequests || last.Body.String() != "[nl] Too many\n" {
		t.Fatalf("burst: %d %q", last.Code, last.Body.String())
	}
}

func TestSiteAccessGateTextEnglish(t *testing.T) {
	x := newGateFixture(t)
	x.set.Mode = siteaccess.ModePassword

	w := x.do("POST", siteaccess.SubmitPath, submitBody("nope"))
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "That password is not right. Try again.") {
		t.Fatalf("wrong password: %d %q", w.Code, w.Body.String())
	}
	big := url.Values{"password": {strings.Repeat("a", siteAccessMaxForm+1)}}.Encode()
	if w := x.do("POST", siteaccess.SubmitPath, big); w.Body.String() != "Bad request\n" {
		t.Fatalf("bad request: %q", w.Body.String())
	}
	last := w
	for range 7 {
		last = x.do("POST", siteaccess.SubmitPath, submitBody("nope"))
	}
	if last.Code != http.StatusTooManyRequests || last.Body.String() != "Too many attempts\n" {
		t.Fatalf("burst: %d %q", last.Code, last.Body.String())
	}
}
