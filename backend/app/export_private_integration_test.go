//go:build integration

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

// dbOn opens the application's database handle on dsn.
func dbOn(t *testing.T, dsn string) *database.DB {
	t.Helper()
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.New(context.Background(), cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

// `hatamoto export` carries private files and `hatamoto import` puts them in
// the new host's private directory; a private file that is missing is reported.
func TestExportImportPrivateMedia_Integration(t *testing.T) {
	ctx := context.Background()
	srcDSN, src := scratchDB(t)
	dstDSN, _ := scratchDB(t)
	if err := migrateUp(ctx, src, quietLogger()); err != nil {
		t.Fatal(err)
	}
	srcData, dstData := t.TempDir(), t.TempDir()
	privFile := filepath.Join(srcData, "private", "media", "q", "closed.pdf")
	if err := os.MkdirAll(filepath.Dir(privFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(privFile, []byte("%PDF-private-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	seed := func(name, path string) {
		t.Helper()
		if _, err := src.Exec(ctx, `INSERT INTO hatamoto_media (filename, original_filename, mime_type, file_size, storage_path, variants, private)
			VALUES ($1, $1, 'application/pdf', 18, $2, '[]', true)`, name, path); err != nil {
			t.Fatal(err)
		}
	}
	seed("closed.pdf", "q/closed.pdf")
	seed("gone.pdf", "q/gone.pdf")

	archive := filepath.Join(t.TempDir(), "site.tar.gz")
	t.Setenv("HATAMOTO_DATA", srcData)
	var out bytes.Buffer
	if err := runExport(ctx, dbOn(t, srcDSN), t.TempDir(), nil, "", []string{archive}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "1 media files") || !strings.Contains(out.String(), "1 media files the site references were not found") {
		t.Errorf("export output = %q, want one exported file and one reported missing", out.String())
	}

	t.Setenv("HATAMOTO_DATA", dstData)
	out.Reset()
	if err := runImport(ctx, dbOn(t, dstDSN), t.TempDir(), nil, "", []string{archive}, quietLogger(), &out); err != nil {
		t.Fatalf("import: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dstData, "private", "media", "q", "closed.pdf"))
	if err != nil || string(got) != "%PDF-private-bytes" {
		t.Errorf("imported private file = %q, %v", got, err)
	}
}
