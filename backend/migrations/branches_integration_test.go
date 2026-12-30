//go:build integration

package migrations_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// TestBranchesMigrationUpDown checks the branches table, its indexes and foreign keys (the session link has none), and that down then up again works.
func TestBranchesMigrationUpDown(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	exec := func(q string, args ...any) error {
		_, err := db.ExecContext(ctx, q, args...)
		return err
	}
	must := func(q string, args ...any) {
		t.Helper()
		if err := exec(q, args...); err != nil {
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

	user := uuid.New()
	must(`INSERT INTO hatamoto_users (id, email, role) VALUES ($1, 'b@example.test', 'owner')`, user)
	run := uuid.New()
	must(`INSERT INTO hatamoto_runs (id, plugin) VALUES ($1, '')`, run)
	var cs int64
	if err := db.QueryRowContext(ctx, `INSERT INTO hatamoto_changesets (run_id, plugin, kind, expires_at)
		VALUES ($1, '', 'edit', 'infinity') RETURNING id`, run).Scan(&cs); err != nil {
		t.Fatal(err)
	}
	branch := uuid.New()
	must(`INSERT INTO hatamoto_branches (id, name, owner_id, changeset_id) VALUES ($1, 'Spring', $2, $3)`, branch, user, cs)
	session := uuid.New()
	must(`INSERT INTO hatamoto_sessions (id, user_id, expires_at, kind, branch_id)
		VALUES ($1, $2, now() + interval '1 hour', 'admin', $3)`, session, user, branch)

	// A second open branch whose name differs only by case is refused.
	if err := exec(`INSERT INTO hatamoto_branches (name) VALUES ('SPRING')`); err == nil {
		t.Fatal("second open branch with the same name was accepted")
	}
	// A merged branch may share the name.
	must(`INSERT INTO hatamoto_branches (name, status, merged_at) VALUES ('spring', 'merged', now())`)
	// One changeset belongs to one branch.
	if err := exec(`INSERT INTO hatamoto_branches (name, changeset_id) VALUES ('other', $1)`, cs); err == nil {
		t.Fatal("a changeset was linked to two branches")
	}

	must(`DELETE FROM hatamoto_changesets WHERE id = $1`, cs)
	if n := count(`SELECT count(*) FROM hatamoto_branches WHERE id = $1 AND changeset_id IS NULL`, branch); n != 1 {
		t.Fatalf("changeset_id not cleared after the changeset was deleted")
	}
	if n := count(`SELECT count(*) FROM hatamoto_sessions WHERE id = $1 AND branch_id = $2`, session, branch); n != 1 {
		t.Fatalf("session branch_id not stored")
	}

	if _, err := p.DownTo(ctx, 202612301300); err != nil {
		t.Fatalf("down: %v", err)
	}
	if n := count(`SELECT count(*) FROM information_schema.tables WHERE table_name = 'hatamoto_branches'`); n != 0 {
		t.Fatal("table still present after down")
	}
	if n := count(`SELECT count(*) FROM information_schema.columns WHERE table_name IN ('hatamoto_sessions','hatamoto_changeset_items') AND column_name IN ('branch_id','branch_rev','saved_by','saved_at')`); n != 0 {
		t.Fatalf("columns still present after down: %d", n)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
