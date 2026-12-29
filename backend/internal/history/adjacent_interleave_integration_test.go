//go:build integration

package history

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Two transactions that interleave their writes: stepping back from the end must always
// move back, never to an instant at or after the current one.
func TestAdjacentInterleavedTransactionsStepBack(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)

	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	for _, id := range ids {
		forgetHistory(t, db, KindMenu, id.String())
	}
	t.Cleanup(func() {
		for _, id := range ids {
			mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, id)
		}
	})

	txA, err := db.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	txB, err := db.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // no-ops once committed
		_ = txA.Rollback(ctx)
		_ = txB.Rollback(ctx)
	})
	ins := func(tx pgx.Tx, id uuid.UUID) {
		t.Helper()
		if _, err := tx.Exec(ctx, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, $2, $2)`, id, "il-"+id.String()[:8]); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	ins(txA, ids[0])
	ins(txB, ids[1])
	ins(txA, ids[2])
	ins(txB, ids[3])
	if err := txA.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := txB.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	var first, end time.Time
	if err := db.Pool().QueryRow(ctx, `SELECT min(valid_from), max(valid_from) FROM hatamoto_history
		WHERE kind = 'menu' AND object_id = ANY($1)`, idStrings(ids)).Scan(&first, &end); err != nil {
		t.Fatal(err)
	}

	const maxSteps = 1000
	at := end
	for i := 0; ; i++ {
		if i == maxSteps {
			t.Fatalf("still stepping back after %d steps", maxSteps)
		}
		prev, _, err := s.Adjacent(ctx, at)
		if err != nil {
			t.Fatal(err)
		}
		if prev == nil || prev.Before(first) {
			break
		}
		if !prev.Before(at) {
			t.Fatalf("step %d: prev %v is not before %v", i, prev, at)
		}
		at = *prev
	}
}
