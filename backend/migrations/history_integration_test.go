//go:build integration

package migrations_test

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

const (
	historyStoreVersion    = 202612251000
	historyKindsVersion    = 202612251010
	historyEntitiesVersion = 202612251020
)

const historyActor = "11111111-2222-3333-4444-555555555555"

func mustExec(t *testing.T, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, q string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func tableCount(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), `SELECT count(*) FROM `+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func histCount(t *testing.T, db *sql.DB, where string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), `SELECT count(*) FROM hatamoto_history WHERE `+where, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// seedBeforeHistory fills one or more objects of every kind on the schema that
// precedes the history migrations.
func seedBeforeHistory(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES
		('00000000-0000-0000-0000-0000000000a1', 'Main', 'main'),
		('00000000-0000-0000-0000-0000000000a2', 'Footer', 'footer')`)
	mustExec(t, db, `INSERT INTO hatamoto_menu_items (menu_id, label, link_type) VALUES
		('00000000-0000-0000-0000-0000000000a1', 'One', 'custom'),
		('00000000-0000-0000-0000-0000000000a1', 'Two', 'custom'),
		('00000000-0000-0000-0000-0000000000a2', 'Three', 'custom')`)
	mustExec(t, db, `INSERT INTO hatamoto_terms (id, kind, slug, name) VALUES
		('00000000-0000-0000-0000-0000000000b1', 'category', 'news', 'News'),
		('00000000-0000-0000-0000-0000000000b2', 'category', 'misc', 'Misc')`)
	mustExec(t, db, `INSERT INTO hatamoto_redirects (id, source_path, target_url) VALUES
		('00000000-0000-0000-0000-0000000000c1', '/a', '/b'),
		('00000000-0000-0000-0000-0000000000c2', '/c', '/d')`)
	mustExec(t, db, `INSERT INTO hatamoto_site_config (company_name, site_access_password_hash, admin_path)
		VALUES ('Example', 'secret-hash', '/x')`)
	mustExec(t, db, `INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ('t1', '{"a":1}')`)
	mustExec(t, db, `INSERT INTO hatamoto_entity_schemas (id, name, slug, schema, settings)
		VALUES ('00000000-0000-0000-0000-0000000000d1', 'Hist', 'hist', '{"type":"object"}', '{}')`)
	mustExec(t, db, `INSERT INTO hatamoto_media (id, filename, original_filename, mime_type, file_size, storage_path) VALUES
		('00000000-0000-0000-0000-0000000000e1', 'a.png', 'a.png', 'image/png', 1, 'uploads/a.png'),
		('00000000-0000-0000-0000-0000000000e2', 'b.png', 'b.png', 'image/png', 2, 'uploads/b.png')`)
	mustExec(t, db, `INSERT INTO hatamoto_entities (id, schema_id, name, slug, status) VALUES
		('00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000d1', 'Live', 'live', 'published'),
		('00000000-0000-0000-0000-0000000000f2', '00000000-0000-0000-0000-0000000000d1', 'Draft', 'draft', 'draft')`)
	mustExec(t, db, `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source)
		VALUES ('theme', 't1', '1.0.0', '{}', '\x00', 'abc123', 'upload')`)
	mustExec(t, db, `UPDATE hatamoto_package_config SET active_theme = 't1'`)
}

// Every existing object gets exactly one open baseline row, and no secret leaks into a snapshot (A3).
func TestHistoryBaselineOnePerObject(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.UpTo(ctx, historyStoreVersion-1); err != nil {
		t.Fatalf("up to previous: %v", err)
	}
	seedBeforeHistory(t, db)
	// Objects per kind that exist before the migration, seeded here or shipped by earlier migrations.
	want := map[string]int{"entity_published": 1, "theme_active": 1}
	for kind, table := range map[string]string{
		"menu": "hatamoto_menus", "menu_item": "hatamoto_menu_items", "term": "hatamoto_terms",
		"redirect": "hatamoto_redirects", "site_config": "hatamoto_site_config",
		"theme_settings": "hatamoto_theme_settings", "entity_schema": "hatamoto_entity_schemas", "media_meta": "hatamoto_media",
	} {
		want[kind] = tableCount(t, db, table)
	}
	if want["menu"] != 2 || want["menu_item"] != 3 || want["site_config"] != 1 || want["media_meta"] != 2 {
		t.Fatalf("seed is off: %v", want)
	}
	var before time.Time
	if err := db.QueryRowContext(ctx, `SELECT now()`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	total := 0
	for kind, n := range want {
		total += n
		if got := histCount(t, db, `kind = $1 AND op = 'baseline' AND valid_to IS NULL AND valid_from >= $2`, kind, before); got != n {
			t.Errorf("%s baselines = %d, want %d", kind, got, n)
		}
	}
	if got := histCount(t, db, `true`); got != total {
		t.Errorf("history rows = %d, want exactly %d", got, total)
	}
	if got := histCount(t, db, `kind = 'site_config' AND (snapshot ? 'site_access_password_hash' OR snapshot ? 'admin_path' OR snapshot ? 'admin_path_set_by')`); got != 0 {
		t.Errorf("site_config snapshot holds a secret key")
	}
	if got := histCount(t, db, `kind = 'site_config' AND snapshot->>'company_name' = 'Example'`); got != 1 {
		t.Errorf("site_config snapshot lacks company_name")
	}
	if got := histCount(t, db, `kind = 'theme_active' AND object_id = 'site' AND snapshot = '{"name":"t1","version":"1.0.0","sha256":"abc123"}'::jsonb`); got != 1 {
		t.Errorf("theme_active baseline has the wrong snapshot")
	}
	if got := histCount(t, db, `kind = 'entity_published' AND object_id = '00000000-0000-0000-0000-0000000000f1'`); got != 1 {
		t.Errorf("published entity baseline missing")
	}
}

// Bare SQL, outside any service, is recorded; excluded-only updates are not (A2).
func TestHistoryTriggersRecordRawSQL(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	const rid = "00000000-0000-0000-0000-0000000000c1"
	mustExec(t, db, `INSERT INTO hatamoto_redirects (id, source_path, target_url) VALUES ($1, '/a', '/b')`, rid)
	if got := histCount(t, db, `kind = 'redirect' AND object_id = $1 AND op = 'insert' AND valid_to IS NULL`, rid); got != 1 {
		t.Fatalf("insert rows = %d, want 1", got)
	}

	mustExec(t, db, `UPDATE hatamoto_redirects SET hit_count = hit_count + 1, updated_at = now() WHERE id = $1`, rid)
	if got := histCount(t, db, `kind = 'redirect' AND object_id = $1`, rid); got != 1 {
		t.Errorf("hit_count update wrote a row: %d rows", got)
	}

	mustExec(t, db, `UPDATE hatamoto_redirects SET target_url = '/z' WHERE id = $1`, rid)
	if got := histCount(t, db, `kind = 'redirect' AND object_id = $1`, rid); got != 2 {
		t.Errorf("rows after change = %d, want 2", got)
	}
	if got := histCount(t, db, `kind = 'redirect' AND object_id = $1 AND op = 'update' AND valid_to IS NULL AND snapshot->>'target_url' = '/z'`, rid); got != 1 {
		t.Errorf("open update row missing")
	}
	if got := histCount(t, db, `kind = 'redirect' AND object_id = $1 AND valid_to IS NOT NULL AND valid_to >= valid_from`, rid); got != 1 {
		t.Errorf("closed row missing or valid_to < valid_from")
	}

	// Two statements on one object in one transaction leave one new row.
	const mid = "00000000-0000-0000-0000-0000000000a1"
	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, 'Main', 'main')`, mid)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, tx, `UPDATE hatamoto_menus SET name = 'Main 2' WHERE id = $1`, mid)
	mustExec(t, tx, `UPDATE hatamoto_menus SET name = 'Main 3' WHERE id = $1`, mid)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := histCount(t, db, `kind = 'menu' AND object_id = $1`, mid); got != 2 {
		t.Errorf("menu rows = %d, want 2 (insert + one per later transaction)", got)
	}
	if got := histCount(t, db, `kind = 'menu' AND object_id = $1 AND valid_to IS NULL AND snapshot->>'name' = 'Main 3'`, mid); got != 1 {
		t.Errorf("open menu row does not hold the last value")
	}

	// Delete closes the open row.
	const tid = "00000000-0000-0000-0000-0000000000b1"
	mustExec(t, db, `INSERT INTO hatamoto_terms (id, kind, slug, name) VALUES ($1, 'category', 'news', 'News')`, tid)
	mustExec(t, db, `DELETE FROM hatamoto_terms WHERE id = $1`, tid)
	if got := histCount(t, db, `kind = 'term' AND object_id = $1 AND valid_to IS NULL`, tid); got != 0 {
		t.Errorf("open term rows after delete = %d, want 0", got)
	}
	if got := histCount(t, db, `kind = 'term' AND object_id = $1 AND valid_to IS NOT NULL`, tid); got != 1 {
		t.Errorf("closed term rows = %d, want 1", got)
	}

	// The actor comes from a transaction-local setting; junk is ignored, never fatal.
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, tx, `SELECT set_config('hatamoto.actor', $1, true)`, historyActor)
	mustExec(t, tx, `UPDATE hatamoto_redirects SET target_url = '/y' WHERE id = $1`, rid)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := histCount(t, db, `kind = 'redirect' AND object_id = $1 AND valid_to IS NULL AND changed_by = $2`, rid, historyActor); got != 1 {
		t.Errorf("changed_by not set from hatamoto.actor")
	}
	if got := histCount(t, db, `kind = 'redirect' AND object_id = $1 AND valid_to IS NOT NULL AND ended_by = $2`, rid, historyActor); got != 1 {
		t.Errorf("ended_by not set from hatamoto.actor")
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, tx, `SELECT set_config('hatamoto.actor', 'not-a-uuid', true)`)
	mustExec(t, tx, `UPDATE hatamoto_redirects SET target_url = '/x' WHERE id = $1`, rid)
	if err := tx.Commit(); err != nil {
		t.Fatalf("a junk actor must not fail the write: %v", err)
	}
	if got := histCount(t, db, `kind = 'redirect' AND object_id = $1 AND valid_to IS NULL AND changed_by IS NULL AND snapshot->>'target_url' = '/x'`, rid); got != 1 {
		t.Errorf("junk actor row wrong")
	}
}

// Entity published state and the active theme are recorded; draft saves are not (A4).
func TestHistoryEntityAndThemeTriggers(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	if _, err := provider(t, db).Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	const sid, eid = "00000000-0000-0000-0000-0000000000d1", "00000000-0000-0000-0000-0000000000f1"
	mustExec(t, db, `INSERT INTO hatamoto_entity_schemas (id, name, slug, schema, settings) VALUES ($1, 'Hist', 'hist', '{"type":"object"}', '{}')`, sid)
	mustExec(t, db, `INSERT INTO hatamoto_entities (id, schema_id, name, slug, status) VALUES ($1, $2, 'E', 'e', 'draft')`, eid, sid)
	mustExec(t, db, `UPDATE hatamoto_entities SET name = 'E2' WHERE id = $1`, eid)
	if got := histCount(t, db, `kind = 'entity_published'`); got != 0 {
		t.Fatalf("draft saves wrote %d rows", got)
	}
	mustExec(t, db, `UPDATE hatamoto_entities SET status = 'published' WHERE id = $1`, eid)
	mustExec(t, db, `UPDATE hatamoto_entities SET name = 'E3' WHERE id = $1`, eid)
	if got := histCount(t, db, `kind = 'entity_published' AND valid_to IS NULL AND snapshot->>'name' = 'E3'`); got != 1 {
		t.Errorf("published edit not recorded")
	}
	if got := histCount(t, db, `kind = 'entity_published'`); got != 2 {
		t.Errorf("rows = %d, want 2", got)
	}
	mustExec(t, db, `UPDATE hatamoto_entities SET status = 'draft' WHERE id = $1`, eid)
	if got := histCount(t, db, `kind = 'entity_published' AND valid_to IS NULL`); got != 0 {
		t.Errorf("unpublish left an open row")
	}

	// Activating a theme, then upgrading its package, each add a theme_active row.
	mustExec(t, db, `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source) VALUES ('theme', 't1', '1.0.0', '{}', '\x00', 'aaa', 'upload')`)
	mustExec(t, db, `UPDATE hatamoto_package_config SET active_theme = 't1'`)
	mustExec(t, db, `UPDATE hatamoto_packages SET version = '1.1.0', sha256 = 'bbb' WHERE name = 't1'`)
	mustExec(t, db, `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source, enabled) VALUES ('plugin', 'p1', '1', '{}', '\x00', 'ccc', 'upload', false)`)
	mustExec(t, db, `UPDATE hatamoto_packages SET enabled = true WHERE name = 'p1'`)
	if got := histCount(t, db, `kind = 'theme_active' AND valid_to IS NULL AND snapshot = '{"name":"t1","version":"1.1.0","sha256":"bbb"}'::jsonb`); got != 1 {
		t.Errorf("theme upgrade not recorded")
	}
	if got := histCount(t, db, `kind = 'theme_active' AND snapshot->>'name' = 't1'`); got != 2 {
		t.Errorf("theme_active t1 rows = %d, want 2 (activate, upgrade; plugin toggles add none)", got)
	}
}

func TestHistoryDownUp(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if _, err := p.DownTo(ctx, historyStoreVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_proc WHERE proname LIKE 'hatamoto_history%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("functions left after down: %d (%v)", n, err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// The definer functions are closed to PUBLIC by the migrations themselves, not
// by default privileges that only cover the role which set them.
func TestHistoryFunctionsNotExecutableByPublic(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.UpTo(ctx, historyStoreVersion-1); err != nil {
		t.Fatalf("up to previous: %v", err)
	}
	mustExec(t, db, `ALTER DEFAULT PRIVILEGES GRANT EXECUTE ON FUNCTIONS TO PUBLIC`)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	rows, err := db.QueryContext(ctx, `SELECT proname FROM pg_proc
		WHERE proname LIKE 'hatamoto_history%' AND pronamespace = 'public'::regnamespace
		AND has_function_privilege('public', oid, 'EXECUTE')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		t.Errorf("%s is executable by PUBLIC", name)
	}
}
