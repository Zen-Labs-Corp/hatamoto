//go:build integration

package history

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A column added after a snapshot was written reads its literal default in the past,
// not NULL; a column whose default is not a literal stays NULL. The column exists only
// inside a transaction that is rolled back, so the shared schema never changes.
func TestRelationFillsLaterColumnDefaults(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()

	id := uuid.New()
	forgetHistory(t, db, KindMenu, id.String())
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, id) })
	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, $2, $2)`, id, "c5-"+id.String()[:8])
	at := mark(t, db)

	tx, err := db.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE hatamoto_menus ADD COLUMN c5_probe text NOT NULL DEFAULT 'x', ADD COLUMN c5_now timestamptz DEFAULT now()`); err != nil {
		t.Fatal(err)
	}

	defs, err := literalDefaults(ctx, tx, Tables())
	if err != nil {
		t.Fatal(err)
	}
	if got := defs["hatamoto_menus"]["c5_probe"]; got != "'x'::text" {
		t.Fatalf("c5_probe default = %q, want 'x'::text", got)
	}
	if _, ok := defs["hatamoto_menus"]["c5_now"]; ok {
		t.Fatal("now() default was kept as a literal")
	}

	read := func(rel string) (*string, *time.Time) {
		t.Helper()
		var probe *string
		var now *time.Time
		q := `WITH hatamoto_menus AS (` + rel + `) SELECT c5_probe, c5_now FROM hatamoto_menus WHERE id = $1`
		if err := tx.QueryRow(ctx, q, id).Scan(&probe, &now); err != nil {
			t.Fatal(err)
		}
		return probe, now
	}
	rel, _ := RelationWith("hatamoto_menus", at, defs)
	probe, now := read(rel)
	if probe == nil || *probe != "x" {
		t.Fatalf("c5_probe at T = %v, want x", probe)
	}
	if now != nil {
		t.Fatalf("c5_now at T = %v, want NULL", now)
	}
	plain, _ := Relation("hatamoto_menus", at)
	if probe, _ := read(plain); probe != nil {
		t.Fatalf("without defaults c5_probe = %q, want NULL", *probe)
	}

	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'hatamoto_menus' AND column_name = 'c5_probe'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("probe column survived the rollback")
	}
}
