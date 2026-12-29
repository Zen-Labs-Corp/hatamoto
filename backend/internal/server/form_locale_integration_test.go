//go:build integration

package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/comment/identity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18nstore"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/render"
)

// localeWire is a server on a Dutch-default site with a French section under
// /fr, owner texts for both locales and one active form with a required field.
func localeWire(t *testing.T) (*Server, string) {
	return localeWireWith(t, `[{"tag":"nl","segment":""},{"tag":"fr-FR","segment":"fr"}]`)
}

// localeWireWith is localeWire with the site's locales JSON chosen by the test.
func localeWireWith(t *testing.T, locales string) (*Server, string) {
	t.Helper()
	e := newWireEnv(t, nil)
	ctx := context.Background()
	if _, err := e.db.Pool().Exec(ctx, `UPDATE hatamoto_site_config SET language='nl', locales=$1::jsonb`, locales); err != nil {
		t.Fatal(err)
	}
	slug := "locale-" + uuid.NewString()[:6]
	if _, err := e.db.Pool().Exec(ctx, `INSERT INTO hatamoto_forms (id,name,slug,fields,settings,status) VALUES ($1,'Locale form',$2,$3::jsonb,'{}'::jsonb,'active')`,
		uuid.New(), slug, `[{"name":"email","label":"Email","type":"email","required":true,"position":1}]`); err != nil {
		t.Fatal(err)
	}
	s, _ := e.server(t, "/admin")
	s.i18n = i18nstore.NewStatic(i18n.Public(), i18n.Overrides{
		"nl": {"core.form.required": "[nl] {label} is required", "core.unsubscribe.invalid_title": "[nl] Link not valid",
			"core.error.internal": "[nl] oops", "core.comment_page.expired_title": "[nl] Expired", "core.comment.signin_bad_email": "[nl] bad email"},
		"fr-FR": {"core.form.required": "[fr-FR] {label} is required",
			"core.error.internal": "[fr-FR] oops", "core.comment.site_team": "[fr-FR] team"},
	})
	return s, slug
}

// The locale of a form error comes from the page URL the form was sent from
// (hm_page, then X-Page-URL), before the Referer, and the site default
// without either. This is the request path the visitor takes, not the helpers.
func TestFormSubmitLocaleFromPageURL(t *testing.T) {
	s, slug := localeWire(t)
	n := 0
	for _, c := range []struct {
		name   string
		body   map[string]any
		header map[string]string
		want   string
	}{
		{"X-Page-URL", nil, map[string]string{"X-Page-URL": "https://site.test/fr/contact"}, "[fr-FR] Email is required"},
		{"hm_page", map[string]any{"hm_page": "https://site.test/fr/contact"}, nil, "[fr-FR] Email is required"},
		{"hm_page beats X-Page-URL", map[string]any{"hm_page": "https://site.test/fr/contact"}, map[string]string{"X-Page-URL": "https://site.test/contact"}, "[fr-FR] Email is required"},
		{"page URL beats a default-locale Referer", nil, map[string]string{"X-Page-URL": "https://site.test/fr/contact", "Referer": "https://site.test/contact"}, "[fr-FR] Email is required"},
		{"page URL beats a French Referer", nil, map[string]string{"X-Page-URL": "https://site.test/contact", "Referer": "https://site.test/fr/contact"}, "[nl] Email is required"},
		{"Referer alone", nil, map[string]string{"Referer": "https://site.test/fr/contact"}, "[fr-FR] Email is required"},
		{"no page URL, no Referer", nil, nil, "[nl] Email is required"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := localeSubmit(t, s, slug, &n, c.body, c.header); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// localeSubmit posts an empty form body to the mounted submit route, expects the
// 400 validation answer and returns the localized error of the email field.
func localeSubmit(t *testing.T, s *Server, slug string, n *int, body map[string]any, header map[string]string) string {
	t.Helper()
	b, _ := jsonx.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/public/forms/"+slug+"/submit", strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	*n++ // the public submit limit is per client address
	req.RemoteAddr = "198.51.100." + strconv.Itoa(*n) + ":5000"
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var out struct {
		Fields map[string]string `json:"fields"`
	}
	if err := jsonx.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Fields["email"]
}

// A locale the owner hid is not served: a submit from its page gets the site
// default locale's text.
func TestFormSubmitHiddenLocaleFallsBack(t *testing.T) {
	s, slug := localeWireWith(t, `[{"tag":"nl","segment":""},{"tag":"fr-FR","segment":"fr","hidden":true}]`)
	n := 0
	got := localeSubmit(t, s, slug, &n, nil, map[string]string{"X-Page-URL": "https://site.test/fr/contact"})
	if got != "[nl] Email is required" {
		t.Errorf("got %q", got)
	}
}

// Plain error bodies take the locale of the Referer's prefix, else the site default.
func TestVisitorTextLocaleFromReferer(t *testing.T) {
	s, _ := localeWire(t)
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Referer", "https://site.test/fr/x")
	if got := s.visitorText(req, idErrInternal); got != "[fr-FR] oops" {
		t.Errorf("with Referer: %q", got)
	}
	if got := s.visitorText(httptest.NewRequest(http.MethodGet, "/x", nil), idErrInternal); got != "[nl] oops" {
		t.Errorf("without Referer: %q", got)
	}
}

// A refused edit answers with the overridden text of the Referer's locale and
// keeps its status.
func TestCommentEditRefusalLocale(t *testing.T) {
	s, _ := localeWire(t)
	s.commentSlot = nil // comments are on for this server
	s.i18n = i18nstore.NewStatic(i18n.Public(), i18n.Overrides{"fr-FR": {idErrForbidden: "[fr-FR] refused"}})
	req := httptest.NewRequest(http.MethodPost, "/-/comments/edit/"+uuid.NewString(), nil)
	req.SetPathValue("commentID", uuid.NewString())
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Referer", "https://site.test/fr/hello")
	rec := httptest.NewRecorder()
	s.serveOwnComment(rec, req, &fakeEditor{}, false, time.Now())
	if rec.Code != http.StatusForbidden || strings.TrimSpace(rec.Body.String()) != "[fr-FR] refused" {
		t.Errorf("%d %.80q", rec.Code, rec.Body)
	}
}

// A staff reply from an account without a name is stored under the Site team
// text of the page's locale.
func TestCommentStaffNameLocale(t *testing.T) {
	s, _ := localeWire(t)
	ctx := context.Background()
	if got := s.commentStaffName(ctx, "/fr/hello"); got != "[fr-FR] team" {
		t.Errorf("fr page: %q", got)
	}
	if got := s.commentStaffName(ctx, "/hello"); got != "Site team" {
		t.Errorf("default page: %q", got)
	}
}

// A Site team override that is blank or longer than a name may be makes the
// English text stand in, so the staff reply still posts.
func TestCommentStaffNameUnusableOverride(t *testing.T) {
	s, _ := localeWire(t)
	for name, text := range map[string]string{"blank": " ", "81 runes": strings.Repeat("é", 81)} {
		s.i18n = i18nstore.NewStatic(i18n.Public(), i18n.Overrides{"nl": {"core.comment.site_team": text}})
		if got := s.commentStaffName(context.Background(), "/hello"); got != "Site team" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// Without render handlers the confirm page is the plain fallback, in the site
// default locale's texts.
func TestCommentFallbackPageLocalized(t *testing.T) {
	s, _ := localeWire(t)
	s.renderHandlers = nil
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/comments/confirm/x", nil)
	s.writeCommentConfirm(rec, req, http.StatusNotFound, &render.CommentConfirmView{Invalid: true}, identity.PageData{State: identity.PageInvalid})
	body := rec.Body.String()
	if !strings.Contains(body, `<html lang="nl">`) || !strings.Contains(body, "<h1>[nl] Expired</h1>") {
		t.Fatalf("status %d: %s", rec.Code, body)
	}
}

// The unsubscribe link carries no locale: the route as the server mounts it
// answers in the default locale's texts.
func TestUnsubscribeRouteUsesDefaultLocale(t *testing.T) {
	s, _ := localeWire(t)
	s.comments = comment.New(s.db, s.cfg.Secret, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, commentUnsubscribePrefix+"not-a-token", nil)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "<h1>[nl] Link not valid</h1>") ||
		!strings.Contains(rec.Body.String(), `lang="nl"`) {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
}
