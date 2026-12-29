//go:build integration

package migrations_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const entryRefsMigration = "202612301200_entry_refs.sql"

func TestEntryRefsMigration(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	if _, err := provider(t, db).Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	exec := func(q string, args ...any) {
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
	if n := count(`SELECT count(*) FROM information_schema.tables WHERE table_name = 'hatamoto_entry_refs'`); n != 1 {
		t.Fatalf("table missing after up")
	}

	user := uuid.New()
	exec(`INSERT INTO hatamoto_entities (id, schema_id, name, slug)
		SELECT $1, id, 'User', 'user' FROM hatamoto_entity_schemas LIMIT 1`, user)

	// No FK on the target: a row for a target that has no entity inserts fine.
	missing := uuid.New()
	exec(`INSERT INTO hatamoto_entry_refs (user_kind, user_id, field_path, target_entity_id, user_entity_id)
		VALUES ('entity', $1::text, 'related', $2, $1::uuid)`, user, missing)
	exec(`INSERT INTO hatamoto_entry_refs (user_kind, user_id, field_path, target_entity_id)
		VALUES ('menu_item', $1::text, $1::text, $2)`, uuid.New(), missing)

	// Re-running the Up statements is a no-op.
	raw, err := os.ReadFile(entryRefsMigration)
	if err != nil {
		t.Fatal(err)
	}
	up := strings.SplitN(strings.SplitN(string(raw), "-- +goose Down", 2)[0], "-- +goose Up", 2)[1]
	exec(up)
	if n := count(`SELECT count(*) FROM hatamoto_entry_refs`); n != 2 {
		t.Fatalf("rows after re-run = %d, want 2", n)
	}

	// Deleting the using entity removes its rows; the menu row stays.
	exec(`DELETE FROM hatamoto_entities WHERE id = $1`, user)
	if n := count(`SELECT count(*) FROM hatamoto_entry_refs WHERE user_kind = 'entity'`); n != 0 {
		t.Fatalf("entity rows after delete = %d, want 0", n)
	}
	if n := count(`SELECT count(*) FROM hatamoto_entry_refs WHERE target_entity_id = $1`, missing); n != 1 {
		t.Fatalf("menu row after delete = %d, want 1", n)
	}
}
