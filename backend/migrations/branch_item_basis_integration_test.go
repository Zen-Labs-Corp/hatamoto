//go:build integration

package migrations_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// TestBranchItemBasisMigrationUpDown checks that the two basis columns are nullable, hold a value, and that down then up again works.
func TestBranchItemBasisMigrationUpDown(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}

	run := uuid.New()
	must(`INSERT INTO hatamoto_runs (id, plugin) VALUES ($1, '')`, run)
	var cs, item int64
	if err := db.QueryRowContext(ctx, `INSERT INTO hatamoto_changesets (run_id, plugin, kind, expires_at)
		VALUES ($1, '', 'edit', 'infinity') RETURNING id`, run).Scan(&cs); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO hatamoto_changeset_items (changeset_id, seq, kind, op)
		VALUES ($1, 1, 'entity', 'upsert') RETURNING id`, cs).Scan(&item); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM hatamoto_changeset_items WHERE id = $1 AND schema_fp IS NULL AND based_at IS NULL`, item); n != 1 {
		t.Fatal("a row saved without the columns must read NULL for both")
	}
	must(`UPDATE hatamoto_changeset_items SET schema_fp = 'page@ab12', based_at = now() WHERE id = $1`, item)
	if n := count(`SELECT count(*) FROM hatamoto_changeset_items WHERE id = $1 AND schema_fp = 'page@ab12' AND based_at IS NOT NULL`, item); n != 1 {
		t.Fatal("basis columns not stored")
	}

	if _, err := p.DownTo(ctx, 202612301400); err != nil {
		t.Fatalf("down: %v", err)
	}
	if n := count(`SELECT count(*) FROM information_schema.columns WHERE table_name = 'hatamoto_changeset_items' AND column_name IN ('schema_fp','based_at')`); n != 0 {
		t.Fatalf("columns still present after down: %d", n)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
