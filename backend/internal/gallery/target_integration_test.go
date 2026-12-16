//go:build integration

package gallery

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

func TestServiceTargetApplySeed_Integration(t *testing.T) {
	ctx := context.Background()
	dbURL, pool := scratchDB(t)
	db, err := database.New(ctx, config.DatabaseConfig{URL: dbURL, MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)

	// The seed lists settings for another theme only, which the target skips; saving them needs an installed theme.
	target, err := NewServiceTarget(ctx, db, nil, "other-theme", t.TempDir(), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	seed, err := LoadSeed("testdata/seed")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 15, 30, 0, 0, time.UTC)
	got, err := ApplySeed(ctx, seed, target, now)
	if err != nil {
		t.Fatalf("ApplySeed: %v", err)
	}

	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	const bySchema = `SELECT count(*) FROM hatamoto_entities e JOIN hatamoto_entity_schemas s ON s.id = e.schema_id
		WHERE s.slug = $1 AND e.status = 'published'`
	if n := count(bySchema, "post"); n != 3 {
		t.Errorf("published posts = %d, want 3", n)
	}
	if n := count(bySchema, "page"); n != 2 {
		t.Errorf("published pages = %d, want 2", n)
	}
	if n := count(`SELECT count(*) FROM hatamoto_site_config WHERE homepage_entity_id IS NOT NULL AND setup_completed_at IS NOT NULL
		AND company_name = 'Sample Journal'`); n != 1 {
		t.Errorf("site config rows with homepage, setup and name = %d, want 1", n)
	}
	if n := count(`SELECT count(*) FROM hatamoto_menu_items i JOIN hatamoto_menus m ON m.id = i.menu_id WHERE m.location = 'header'`); n != 3 {
		t.Errorf("header menu items = %d, want 3", n)
	}
	if n := count(`SELECT count(*) FROM hatamoto_entities WHERE name = 'First harvest notes'
		AND published_at = '2026-12-13 09:00:00+00' AND byline_person_id IS NOT NULL`); n != 1 {
		t.Errorf("first post dates/byline rows = %d, want 1", n)
	}
	if n := count(`SELECT count(*) FROM hatamoto_entity_terms`); n != 3 {
		t.Errorf("entity terms = %d, want 3", n)
	}
	if n := count(`SELECT count(*) FROM hatamoto_media`); n != 2 {
		t.Errorf("media rows = %d, want 2", n)
	}
	if got.FirstPost.URL == "" || got.PostArchive == "" || got.FirstCategory.URL != "/category/notes" || got.Author.URL != "/author/sam-writer" {
		t.Errorf("Seeded = %+v", got)
	}
}
