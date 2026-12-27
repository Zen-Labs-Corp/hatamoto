//go:build integration

package server

import (
	"context"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18nstore"
	"hatamoto.dev/core/internal/render"
)

// An owner override saved through the store reaches the page view's localizer
// by the page locale, and a populated store leaves the render path working.
func TestI18nOverrideReachesPageView(t *testing.T) {
	ctx := context.Background()
	e := newWireEnv(t, nil)
	if _, err := e.db.Pool().Exec(ctx, `UPDATE hatamoto_site_config SET language='en',
		locales='[{"tag":"en","segment":""},{"tag":"fr","segment":"fr"}]'::jsonb`); err != nil {
		t.Fatal(err)
	}
	s, _ := e.server(t, "/admin")
	cat := i18n.MustCatalog(i18n.Entry{ID: "core.test.hello", Text: "Hello"})
	s.i18n = i18nstore.New(e.db, s.logger, cat)
	t.Cleanup(func() {
		_, _ = e.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_i18n_overrides`)
	})

	hello := func(locale string) string {
		v := &render.PageView{Locale: locale}
		s.applyStrings(ctx, v)
		return v.Localizer.T("core.test.hello")
	}
	if got := hello("fr"); got != "Hello" {
		t.Fatalf("before any override: %q", got)
	}
	if err := s.i18n.Set(ctx, "fr", "core.test.hello", "[fr] Hello"); err != nil {
		t.Fatal(err)
	}
	for locale, want := range map[string]string{"fr": "[fr] Hello", "": "Hello", "fr-CA": "[fr] Hello"} {
		if got := hello(locale); got != want {
			t.Errorf("locale %q: %q, want %q", locale, got, want)
		}
	}
	// The empty test site has no home page: a 404 is fine, a 5xx is not.
	if rec := get(s, "/"); rec.Code >= 500 {
		t.Errorf("GET /: %d", rec.Code)
	}
}
