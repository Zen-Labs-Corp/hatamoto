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

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/redirect"
)

// A stored redirect from an old "/p/<slug>" address answers over the full
// server (GET, HEAD, trailing slash), while an unknown "/p/<x>" and an unknown
// "/p/<plugin>/..." stay a 404 page. Installed plugin paths under /p are
// covered by TestPackages (packages_integration_test.go, "/p/capa/who/ada").
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run TestImportRedirects_PSlugAnswersStoredRedirect
func TestImportRedirects_PSlugAnswersStoredRedirect(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set - skipping /p/{slug} redirect integration test")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "p-slug-it")
	t.Setenv("HATAMOTO_SITE_NAME", "P Slug IT")
	t.Setenv("PUBLIC_BASE_URL", "https://p-slug-it.example.test")
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("ENVIRONMENT", "development")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := database.New(ctx, cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Pool().Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	suffix := uuid.NewString()[:8]
	slug := "hello-import-" + suffix
	source := "/p/" + slug
	target := "/" + slug
	schemaID := uuid.New()
	exec(`INSERT INTO hatamoto_entity_schemas (id,name,slug,schema,settings) VALUES ($1,$2,$2,'{"type":"object"}',$3)`,
		schemaID, "pslug-"+suffix, `{"url_pattern":"/{slug}"}`)
	exec(`INSERT INTO hatamoto_entities (id,schema_id,name,slug,locale,status,published_at,attributes)
		VALUES ($1,$2,'Hello import',$3,'en','published',now(),'{}'::jsonb)`, uuid.New(), schemaID, slug)

	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rd, err := srv.redirectService.CreateRedirect(ctx, &redirect.CreateRedirectInput{
		SourcePath: source, TargetURL: target, StatusCode: http.StatusMovedPermanently})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_redirects WHERE id=$1`, rd.ID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entities WHERE schema_id=$1`, schemaID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_entity_schemas WHERE id=$1`, schemaID)
	})

	do := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.router.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec
	}
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, source},
		{http.MethodHead, source},
		{http.MethodGet, source + "/"},
	} {
		rec := do(c.method, c.path)
		if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != target {
			t.Errorf("%s %s: %d -> %q, want 301 -> %q", c.method, c.path, rec.Code, rec.Header().Get("Location"), target)
		}
	}
	for _, path := range []string{"/p/no-such-thing-" + suffix, "/p/no-such-plugin-" + suffix + "/x"} {
		rec := do(http.MethodGet, path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d, want 404", path, rec.Code)
		}
	}
	if ct := do(http.MethodGet, "/p/no-such-thing-"+suffix).Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("unknown /p/<x> Content-Type = %q, want text/html", ct)
	}
}
