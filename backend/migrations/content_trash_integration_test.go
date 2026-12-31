//go:build integration

package migrations_test

import (
	"context"
	"strings"
	"testing"
)

// contentTrashVersion is 202612311000_content_trash; Down rolls back to just below it.
const contentTrashVersion = 202612311000

// TestContentTrashMigration checks the widened status check, the media trash table, the
// retention default and that Down purges trashed rows and Up can run again.
func TestContentTrashMigration(t *testing.T) {
	ctx := context.Background()
	db, flat := entityLocaleDB(t)
	exec := func(q string, args ...any) error {
		_, err := db.ExecContext(ctx, q, args...)
		return err
	}
	if err := exec(`INSERT INTO hatamoto_entities (schema_id, name, slug) VALUES ($1, 'a', 'a'), ($1, 'b', 'b')`, flat); err != nil {
		t.Fatal(err)
	}
	if err := exec(`UPDATE hatamoto_entities SET status = 'trashed', trashed_at = now(),
		trash_state = '{"status":"published","slug":"a"}' WHERE slug = 'a'`); err != nil {
		t.Fatalf("trash an entity: %v", err)
	}
	err := exec(`UPDATE hatamoto_entities SET status = 'bogus' WHERE slug = 'b'`)
	if err == nil || !strings.Contains(err.Error(), "23514") {
		t.Fatalf("unknown status: %v, want a check violation", err)
	}
	if err := exec(`INSERT INTO hatamoto_media_trash (id, row) VALUES (gen_random_uuid(), '{}')`); err != nil {
		t.Fatalf("media trash row: %v", err)
	}
	var def string
	if err := db.QueryRowContext(ctx, `SELECT column_default FROM information_schema.columns
		WHERE table_name = 'hatamoto_site_config' AND column_name = 'trash_retention_days'`).Scan(&def); err != nil || def != "30" {
		t.Fatalf("retention default = %q (%v), want 30", def, err)
	}

	if _, err := provider(t, db).DownTo(ctx, contentTrashVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM hatamoto_entities WHERE slug = 'a'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("trashed entity left = %d (%v)", n, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM hatamoto_entities WHERE slug = 'b'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("live entity = %d (%v), want 1", n, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_name = 'hatamoto_media_trash'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("media trash table left = %d (%v)", n, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE (table_name = 'hatamoto_entities' AND column_name IN ('trashed_at','trashed_by','trash_state'))
		   OR (table_name = 'hatamoto_site_config' AND column_name = 'trash_retention_days')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("columns left = %d (%v)", n, err)
	}

	if _, err := provider(t, db).Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if err := exec(`UPDATE hatamoto_entities SET status = 'trashed' WHERE slug = 'b'`); err != nil {
		t.Fatalf("trash after re-up: %v", err)
	}
}
