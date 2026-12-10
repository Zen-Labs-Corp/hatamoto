//go:build integration

package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/pmlink"
)

// A1 against Postgres: an upload into a private folder gets no public URL,
// lands in the private root, is not served by /media and is served by its link.
//
// DATABASE_URL=... go test -tags integration ./internal/server -run PrivateMediaPostgres
func TestPrivateMediaPostgres(t *testing.T) {
	dsn := os.Getenv("HATAMOTO_TEST_DB_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("DATABASE_URL not set: skipping (needs Postgres)")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: scratchMigratedDB(t, dsn), MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	base := t.TempDir()
	privRoot := filepath.Join(base, "private", "media")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := media.NewPostgresRepository(db)
	svc := media.NewService(repo, media.Config{UploadDir: filepath.Join(base, "uploads"), BaseURL: "/media", MaxSizeMB: 10, PrivateDir: privRoot}, logger)
	if err := repo.SetFolderPrivate(ctx, "Secret", true, nil); err != nil {
		t.Fatal(err)
	}
	s := &Server{logger: logger, mediaService: svc, pmSigner: pmlink.New("a-test-secret-of-some-length")}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /media/{rest...}", s.handleServeMedia)
	mux.HandleFunc("GET "+pmlink.Prefix+"{token}", s.handlePrivateMediaLink)

	b := testPNG(t)
	m, err := svc.UploadInFolder(ctx, nil, bytes.NewReader(b), "a.png", "Secret", int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if !m.Private || m.PublicURL != nil {
		t.Fatalf("private = %v public_url = %v", m.Private, m.PublicURL)
	}
	if _, err := os.Stat(filepath.Join(privRoot, filepath.FromSlash(m.StoragePath))); err != nil {
		t.Errorf("bytes are not in the private root: %v", err)
	}
	if rec := serveOn(mux, "/media/"+m.StoragePath); rec != 404 {
		t.Errorf("GET /media/%s = %d, want 404", m.StoragePath, rec)
	}
	tok, err := s.pmSigner.Sign(pmlink.Claims{Kind: pmlink.KindFile, ID: m.ID, Size: "original", Exp: time.Now().Add(time.Hour).Truncate(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	if rec := serveOn(mux, "/-/pm/"+tok); rec != 200 {
		t.Errorf("link = %d, want 200", rec)
	}
}

func serveOn(h http.Handler, path string) int {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code
}
