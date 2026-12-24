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
	"hatamoto.dev/core/internal/wpimport"
)

// An owner rule from an old WordPress upload address redirects over the full
// server, although /wp-content/ is on the scanner probe list; the same kind of
// path without a rule is still refused.
func TestWPContentRuleRedirects_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "wp-content-it")
	t.Setenv("HATAMOTO_SITE_NAME", "WP Content IT")
	t.Setenv("PUBLIC_BASE_URL", "https://wp-content-it.example.test")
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
	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	suffix := uuid.NewString()[:8]
	source := "/wp-content/uploads/2020/01/brochure-" + suffix + ".pdf"
	rd, err := srv.redirectService.CreateRedirect(ctx, &redirect.CreateRedirectInput{
		SourcePath: source, TargetURL: "/media/brochure-" + suffix + ".pdf", StatusCode: http.StatusMovedPermanently})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_redirects WHERE id=$1`, rd.ID)
	})

	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	if rec := get(source); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != rd.TargetURL {
		t.Errorf("GET %s: %d -> %q, want 301 -> %q", source, rec.Code, rec.Header().Get("Location"), rd.TargetURL)
	}
	// A file an import brought: its old address and every size of it.
	var fileID uuid.UUID
	fileURL := "/uploads/photo-" + suffix + ".jpg"
	if err := db.Pool().QueryRow(ctx, `INSERT INTO hatamoto_media (filename, original_filename, mime_type, file_size, storage_path, public_url)
		VALUES ($1, $1, 'image/jpeg', 1, $1, $2) RETURNING id`, "photo-"+suffix+".jpg", fileURL).Scan(&fileID); err != nil {
		t.Fatal(err)
	}
	store := wpimport.NewStore(db.Pool(), "https://wpfiles-"+suffix+".example.test")
	run, err := store.StartRun(ctx, wpimport.RunRunning, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_import_map WHERE target_id=$1`, fileID)
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_import_runs WHERE id=$1`, run.ID)
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_media WHERE id=$1`, fileID)
	})
	old := "/wp-content/uploads/2020/01/photo-" + suffix
	if err := store.Put(ctx, run.ID, wpimport.KindMedia, wpimport.OldFileSourceID(old+".jpg"), fileID, ""); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{old + ".jpg", old + "-300x200.jpg", old + "-scaled.jpg"} {
		if rec := get(path); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != fileURL {
			t.Errorf("GET %s: %d -> %q, want 301 -> %q", path, rec.Code, rec.Header().Get("Location"), fileURL)
		}
	}
	for _, path := range []string{"/wp-content/uploads/2020/01/other-" + suffix + ".pdf", "/wp-login.php"} {
		if rec := get(path); rec.Code != http.StatusNotFound || rec.Header().Get("Location") != "" {
			t.Errorf("GET %s: %d -> %q, want a refused 404", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}
