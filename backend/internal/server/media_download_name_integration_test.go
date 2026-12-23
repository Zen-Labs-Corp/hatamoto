//go:build integration

package server

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

func TestDBMediaName(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set, skipping integration test")
	}
	cfg, err := config.Load()
	must(t, err, "setup")
	db, err := database.New(context.Background(), cfg.Database)
	must(t, err, "setup")
	t.Cleanup(db.Close)
	ctx := context.Background()

	pub, priv := uuid.NewString(), uuid.NewString()
	for _, r := range []struct {
		hex     string
		private bool
		name    string
	}{{pub, false, "Product-Brochure-2025.pdf"}, {priv, true, "Secret.pdf"}} {
		id := uuid.New()
		_, err = db.Pool().Exec(ctx, `INSERT INTO hatamoto_media (id, filename, original_filename, mime_type, file_size, storage_path, public_url, private)
			VALUES ($1, $2, $3, 'application/pdf', 10, $4, $5, $6)`,
			id, r.hex+".pdf", r.name, "dn/"+r.hex+".pdf", "/media/dn/"+r.hex+".pdf", r.private)
		must(t, err, "insert media")
		t.Cleanup(func() { _, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_media WHERE id = $1`, id) })
	}

	lookup := dbMediaName(db)
	for rel, want := range map[string]string{
		"dn/" + pub + ".pdf":  "Product-Brochure-2025.pdf",
		"dn/" + priv + ".pdf": "",
		"dn/unknown.pdf":      "",
	} {
		got, err := lookup(ctx, rel)
		if err != nil || got != want {
			t.Errorf("dbMediaName(%q) = %q, %v; want %q", rel, got, err, want)
		}
	}
}
