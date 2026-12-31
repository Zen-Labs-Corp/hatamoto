//go:build integration

package migrations_test

import (
	"context"
	"testing"
)

const importUndoLedgerVersion = 202612311400

// TestImportUndoLedgerMigration checks the ledger table, its cascade and CHECKs,
// the default state of runs that predate it, and Down followed by Up.
func TestImportUndoLedgerMigration(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.UpTo(ctx, importUndoLedgerVersion-1); err != nil {
		t.Fatal(err)
	}
	const runID = "5a1b0000-0000-4000-8000-000000000001"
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
	must(`INSERT INTO hatamoto_import_runs (id, source, source_ref) VALUES ($1, 'wordpress', 'https://old.example.test')`, runID)
	if _, err := p.UpTo(ctx, importUndoLedgerVersion); err != nil {
		t.Fatalf("up: %v", err)
	}

	var state string
	if err := db.QueryRowContext(ctx, `SELECT undo_state FROM hatamoto_import_runs WHERE id = $1`, runID).Scan(&state); err != nil || state != "none" {
		t.Fatalf("existing run undo_state = %q (%v), want none", state, err)
	}

	const ins = `INSERT INTO hatamoto_import_ledger (run_id, kind, target, action, before_at) VALUES ($1, $2, $3, $4, now())`
	must(ins, runID, "entity", "e1", "created")
	if err := exec(ins, runID, "entity", "e1", "created"); err == nil {
		t.Error("duplicate (run, kind, target) accepted, want primary key violation")
	}
	if err := exec(ins, runID, "entity", "e2", "bogus"); err == nil {
		t.Error("action 'bogus' accepted, want CHECK violation")
	}
	if err := exec(ins, runID, "nonsense", "e2", "created"); err == nil {
		t.Error("kind 'nonsense' accepted, want CHECK violation")
	}
	if err := exec(`UPDATE hatamoto_import_runs SET undo_state = 'bogus' WHERE id = $1`, runID); err == nil {
		t.Error("undo_state 'bogus' accepted, want CHECK violation")
	}

	must(`DELETE FROM hatamoto_import_runs WHERE id = $1`, runID)
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM hatamoto_import_ledger`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("ledger rows after run delete = %d (%v), want 0 (cascade)", n, err)
	}

	if _, err := p.DownTo(ctx, importUndoLedgerVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
