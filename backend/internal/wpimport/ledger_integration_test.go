//go:build integration

package wpimport

import (
	"context"
	"os"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

// The ledger store: undo is enabled on a fresh and on a resumed scanned run, a
// resumed old run stays without it, the upsert keeps the first action and moves
// the after version, and a broken ledger records nothing more.
func TestLedgerStore_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	pool := db.Pool()
	const host = "ledger.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_runs WHERE source_ref LIKE '%`+host+`'`)
	}
	cleanup()
	t.Cleanup(cleanup)
	store := NewStore(pool, "https://"+host)

	state := func(id any) (st string, since bool) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT undo_state, undo_since IS NOT NULL FROM hatamoto_import_runs WHERE id = $1`, id).Scan(&st, &since); err != nil {
			t.Fatal(err)
		}
		return st, since
	}

	run, err := store.StartRun(ctx, RunRunning, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st, since := state(run.ID); st != "ready" || !since {
		t.Fatalf("started run: undo_state=%q since=%v, want ready with undo_since", st, since)
	}

	scanned, err := store.StartRun(ctx, RunScanned, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := state(scanned.ID); st != "none" {
		t.Fatalf("scanned run: undo_state=%q, want none until resumed", st)
	}
	if err := store.ResumeRun(ctx, scanned.ID); err != nil {
		t.Fatal(err)
	}
	if st, since := state(scanned.ID); st != "ready" || !since {
		t.Fatalf("resumed scanned run: undo_state=%q since=%v, want ready", st, since)
	}

	old, err := store.StartRun(ctx, RunCompleted, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_import_runs SET undo_state = 'none', undo_since = NULL WHERE id = $1`, old.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.ResumeRun(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	if st, since := state(old.ID); st != "none" || since {
		t.Fatalf("resumed old run: undo_state=%q since=%v, want none", st, since)
	}
	if err := store.Ledger(ctx, old.ID, LedgerEntry{Kind: LedgerTerm, Target: "t", Action: ActionCreated}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_import_ledger WHERE run_id = $1`, old.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("ledger rows of a run without undo = %d (%v), want 0", n, err)
	}

	v1, v2, v3 := 1, 2, 3
	const target = "11111111-1111-4111-8111-111111111111"
	if err := store.Ledger(ctx, run.ID, LedgerEntry{Kind: LedgerEntity, Target: target, Action: ActionChanged, Label: "A", BeforeVersion: &v1, AfterVersion: &v2}); err != nil {
		t.Fatal(err)
	}
	if err := store.Ledger(ctx, run.ID, LedgerEntry{Kind: LedgerEntity, Target: target, Action: ActionCreated, Label: "B", BeforeVersion: &v2, AfterVersion: &v3}); err != nil {
		t.Fatal(err)
	}
	var action, label string
	var before, after int
	var beforeAtIsSince bool
	if err := pool.QueryRow(ctx, `SELECT l.action, l.label, l.before_version, l.after_version, l.before_at = r.undo_since
		FROM hatamoto_import_ledger l JOIN hatamoto_import_runs r ON r.id = l.run_id WHERE l.run_id = $1`, run.ID).
		Scan(&action, &label, &before, &after, &beforeAtIsSince); err != nil {
		t.Fatal(err)
	}
	if action != ActionChanged || before != 1 || after != 3 || label != "B" || !beforeAtIsSince {
		t.Fatalf("upsert: action=%s before=%d after=%d label=%s beforeAtIsSince=%v", action, before, after, label, beforeAtIsSince)
	}

	if err := store.BreakLedger(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	if st, _ := state(run.ID); st != "broken" {
		t.Fatalf("undo_state = %q, want broken", st)
	}
	if err := store.Ledger(ctx, run.ID, LedgerEntry{Kind: LedgerTerm, Target: "x", Action: ActionCreated}); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_import_ledger WHERE run_id = $1`, run.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("ledger rows after break = %d (%v), want 1", n, err)
	}
}
