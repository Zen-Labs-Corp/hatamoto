//go:build integration

package migrations_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
)

const historyTriggerCostVersion = 202612261600

const openThemeActiveLock = `SELECT id FROM hatamoto_history
	WHERE kind = 'theme_active' AND object_id = 'site' AND valid_to IS NULL FOR UPDATE NOWAIT`

// A package write that leaves the active theme as it was takes no lock on the
// open theme_active row; a real change still does, and is recorded.
func TestHistoryThemeActiveNoLockWhenUnchanged(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	if _, err := provider(t, db).Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	mustExec(t, db, `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source) VALUES ('theme', 't1', '1.0.0', '{}', '\x00', 'aaa', 'upload')`)
	mustExec(t, db, `UPDATE hatamoto_package_config SET active_theme = 't1'`)
	const open = `kind = 'theme_active' AND object_id = 'site' AND valid_to IS NULL`
	if got := histCount(t, db, open); got != 1 {
		t.Fatalf("open theme_active rows = %d, want 1 (the lock probe would pass vacuously)", got)
	}

	for _, w := range []struct{ name, sql string }{
		{"plugin insert", `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source, enabled) VALUES ('plugin', 'p1', '1', '{}', '\x00', 'ccc', 'upload', false)`},
		{"plugin toggle", `UPDATE hatamoto_packages SET enabled = NOT enabled WHERE kind = 'theme'`},
		{"zero-row update", `UPDATE hatamoto_packages SET version = version WHERE name = 'nope'`},
		{"same active theme", `UPDATE hatamoto_package_config SET active_theme = active_theme`},
	} {
		t.Run(w.name, func(t *testing.T) {
			tx1, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx1.Rollback() }()
			mustExec(t, tx1, w.sql)
			tx2, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx2.Rollback() }()
			var id int64
			if err := tx2.QueryRowContext(ctx, openThemeActiveLock).Scan(&id); err != nil {
				t.Fatalf("theme_active row is locked by a write that changes no theme: %v", err)
			}
		})
	}

	// Control: a real upgrade holds the lock, and is recorded on commit.
	tx1, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx1.Rollback() }()
	mustExec(t, tx1, `UPDATE hatamoto_packages SET version = '1.1.0', sha256 = 'bbb' WHERE name = 't1'`)
	tx2, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx2.Rollback() }()
	var id int64
	err = tx2.QueryRowContext(ctx, openThemeActiveLock).Scan(&id)
	var pgErr interface{ SQLState() string }
	if !errors.As(err, &pgErr) || pgErr.SQLState() != "55P03" {
		t.Fatalf("a theme upgrade must hold the row lock (55P03), got %v", err)
	}
	_ = tx2.Rollback()
	if err := tx1.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := histCount(t, db, open+` AND snapshot = '{"name":"t1","version":"1.1.0","sha256":"bbb"}'::jsonb`); got != 1 {
		t.Errorf("theme upgrade not recorded")
	}
}

// Updates that change only the keys the snapshot leaves out write nothing;
// any other column still records.
func TestHistoryEntityUpdateWhen(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	if _, err := provider(t, db).Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	const sid, eid = "00000000-0000-0000-0000-0000000000d1", "00000000-0000-0000-0000-0000000000f1"
	mustExec(t, db, `INSERT INTO hatamoto_entity_schemas (id, name, slug, schema, settings) VALUES ($1, 'Hist', 'hist', '{"type":"object"}', '{}')`, sid)
	mustExec(t, db, `INSERT INTO hatamoto_entities (id, schema_id, name, slug, status) VALUES ($1, $2, 'E', 'e', 'published')`, eid, sid)
	const pub = `kind = 'entity_published'`
	n0 := histCount(t, db, pub)
	if n0 != 1 {
		t.Fatalf("rows after publishing insert = %d, want 1", n0)
	}

	mustExec(t, db, `UPDATE hatamoto_entities SET updated_at = now() + interval '1 hour', version = version + 1 WHERE id = $1`, eid)
	if got := histCount(t, db, pub); got != n0 {
		t.Errorf("updated_at/version-only update wrote %d rows", got-n0)
	}
	mustExec(t, db, `UPDATE hatamoto_entities SET sort_order = sort_order + 1 WHERE id = $1`, eid)
	if got := histCount(t, db, pub); got != n0+1 {
		t.Errorf("sort_order update: rows = %d, want %d", got, n0+1)
	}
	if got := histCount(t, db, pub+` AND valid_to IS NULL AND (snapshot->>'sort_order')::int = 1`); got != 1 {
		t.Errorf("open row does not carry the new sort_order")
	}
	mustExec(t, db, `UPDATE hatamoto_entities SET attributes = '{"content":"x"}' WHERE id = $1`, eid)
	if got := histCount(t, db, pub); got != n0+2 {
		t.Errorf("attributes update: rows = %d, want %d", got, n0+2)
	}
	mustExec(t, db, `UPDATE hatamoto_entities SET name = 'E2' WHERE id = $1`, eid)
	if got := histCount(t, db, pub); got != n0+3 {
		t.Errorf("name update: rows = %d, want %d", got, n0+3)
	}
	mustExec(t, db, `UPDATE hatamoto_entities SET status = 'draft' WHERE id = $1`, eid)
	if got := histCount(t, db, pub+` AND valid_to IS NULL`); got != 0 {
		t.Errorf("unpublish left an open row")
	}
}

// Guard: every hatamoto_entities column but the four the snapshot leaves out is
// compared by the UPDATE trigger's WHEN. A new column must be added in a migration.
func TestHistoryEntityTriggerListsEveryColumn(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	if _, err := provider(t, db).Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	rows, err := db.QueryContext(ctx, `SELECT column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'hatamoto_entities'
		AND column_name NOT IN ('updated_at', 'updated_by', 'version', 'search_vector')`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(cols) == 0 {
		t.Fatal("no columns found")
	}
	var def string
	if err := db.QueryRowContext(ctx, `SELECT pg_get_triggerdef(oid) FROM pg_trigger
		WHERE tgname = 'trg_history_upd_entities' AND tgrelid = 'hatamoto_entities'::regclass`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	for _, c := range cols {
		for _, side := range []string{"old", "new"} {
			if !regexp.MustCompile(`(?i)\b` + side + `\.` + regexp.QuoteMeta(c) + `\b`).MatchString(def) {
				t.Errorf("column %s is not compared by trg_history_upd_entities (%s side): add it in a new migration", c, side)
			}
		}
	}
}

func TestHistoryTriggerCostDownUp(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	const trigDef = `SELECT pg_get_triggerdef(oid) FROM pg_trigger WHERE tgname = 'trg_history_upd_entities' AND tgrelid = 'hatamoto_entities'::regclass`
	const themeSrc = `SELECT prosrc FROM pg_proc WHERE proname = 'hatamoto_history_theme_active'`
	get := func(q string) string {
		var s string
		if err := db.QueryRowContext(ctx, q).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if strings.Contains(get(trigDef), "to_jsonb") || !strings.Contains(get(themeSrc), "cur = snap") {
		t.Fatal("up did not install the new trigger and function")
	}
	if _, err := p.DownTo(ctx, historyTriggerCostVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if !strings.Contains(get(trigDef), "to_jsonb") || strings.Contains(get(themeSrc), "cur = snap") {
		t.Error("down did not restore the previous trigger and function")
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if strings.Contains(get(trigDef), "to_jsonb") {
		t.Error("up again kept the old WHEN")
	}
}
