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

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18nstore"
	"hatamoto.dev/core/internal/jsonx"
)

// localeWire is a server on a Dutch-default site with a French section under
// /fr, owner texts for both locales and one active form with a required field.
func localeWire(t *testing.T) (*Server, string) {
	t.Helper()
	e := newWireEnv(t, nil)
	ctx := context.Background()
	if _, err := e.db.Pool().Exec(ctx, `UPDATE hatamoto_site_config SET language='nl',
		locales='[{"tag":"nl","segment":""},{"tag":"fr-FR","segment":"fr"}]'::jsonb`); err != nil {
		t.Fatal(err)
	}
	slug := "locale-" + uuid.NewString()[:6]
	if _, err := e.db.Pool().Exec(ctx, `INSERT INTO hatamoto_forms (id,name,slug,fields,settings,status) VALUES ($1,'Locale form',$2,$3::jsonb,'{}'::jsonb,'active')`,
		uuid.New(), slug, `[{"name":"email","label":"Email","type":"email","required":true,"position":1}]`); err != nil {
		t.Fatal(err)
	}
	s, _ := e.server(t, "/admin")
	s.i18n = i18nstore.NewStatic(i18n.Public(), i18n.Overrides{
		"nl":    {"core.form.required": "[nl] {label} is required", "core.unsubscribe.invalid_title": "[nl] Link not valid"},
		"fr-FR": {"core.form.required": "[fr-FR] {label} is required"},
	})
	return s, slug
}

// The locale of a form error comes from the page URL the form was sent from
// (hm_page, then X-Page-URL), before the Referer, and the site default
// without either. This is the request path the visitor takes, not the helpers.
func TestFormSubmitLocaleFromPageURL(t *testing.T) {
	s, slug := localeWire(t)
	n := 0
	submit := func(body map[string]any, header map[string]string) string {
		t.Helper()
		b, _ := jsonx.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/public/forms/"+slug+"/submit", strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		n++ // the public submit limit is per client address
		req.RemoteAddr = "198.51.100." + strconv.Itoa(n) + ":5000"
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
			if got := submit(c.body, c.header); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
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
