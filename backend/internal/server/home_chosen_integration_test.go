//go:build integration

package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

// The page chosen as the homepage in Settings > General is what "/" shows,
// also under a theme whose home layout lists the latest posts. A WordPress
// import sets that page for a site whose front page was a static page; under
// such a theme the imported home page was nowhere to be seen.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run ChosenHome
func TestChosenHomeUnderABlogTheme_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set: integration test skipped")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "ch-it")
	t.Setenv("HATAMOTO_SITE_NAME", "CH IT")
	t.Setenv("SMTP_FROM", "it@example.test")
	t.Setenv("SMTP_FROM_NAME", "CH IT")
	t.Setenv("PUBLIC_BASE_URL", "https://ch-it.example.test")
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("ENVIRONMENT", "development")
	t.Setenv("MEDIA_UPLOAD_DIR", t.TempDir())
	cfg, err := config.Load()
	must(t, err, "setup")
	ctx := context.Background()
	db, err := database.New(ctx, cfg.Database)
	must(t, err, "setup")
	t.Cleanup(db.Close)
	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	must(t, srv.renderEngine.SetTheme(fstest.MapFS{
		"theme.json":          {Data: []byte(`{"name":"ch-blog","version":"1.0.0"}`)},
		"layouts/home.html":   {Data: []byte(`{{define "content"}}<section class="blog-front">Latest stories</section>{{end}}`)},
		"layouts/single.html": {Data: []byte(`{{define "content"}}<article class="page-layout">{{template "page-body" .}}</article>{{end}}`)},
	}), "theme")

	sfx := uuid.NewString()[:6]
	var homeID uuid.UUID
	must(t, db.Pool().QueryRow(ctx, `INSERT INTO hatamoto_entities (schema_id, name, slug, status, published_at, attributes)
		SELECT id, 'Home', $1, 'published', now(), '{"content":"<p>Gutters fixed right the first time</p>"}'::jsonb
		FROM hatamoto_entity_schemas WHERE slug = 'page' RETURNING id`, "ch-home-"+sfx).Scan(&homeID), "setup")
	var prevHome *uuid.UUID
	hadSite := db.Pool().QueryRow(ctx, `SELECT homepage_entity_id FROM hatamoto_site_config`).Scan(&prevHome) == nil
	_, err = db.Pool().Exec(ctx, `INSERT INTO hatamoto_site_config (company_name, homepage_entity_id) VALUES ('CH IT', $1)
		ON CONFLICT (id) DO UPDATE SET homepage_entity_id = EXCLUDED.homepage_entity_id`, homeID)
	must(t, err, "setup")
	t.Cleanup(func() {
		c := context.Background()
		if hadSite {
			_, _ = db.Pool().Exec(c, `UPDATE hatamoto_site_config SET homepage_entity_id = $1`, prevHome)
		} else {
			_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_site_config`)
		}
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE id = $1`, homeID)
	})
	srv.siteConfig.Invalidate()

	rec := httptest.NewRecorder()
	srv.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "Gutters fixed right the first time") || !strings.Contains(body, `class="page-layout"`) {
		t.Errorf("/ = %d, want the chosen page drawn by the page layouts:\n%.1500s", rec.Code, body)
	}
	if strings.Contains(body, "blog-front") {
		t.Error("/ still shows the theme's list of posts in place of the chosen homepage")
	}
}
