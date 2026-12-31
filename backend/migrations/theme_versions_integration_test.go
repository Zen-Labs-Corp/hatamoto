//go:build integration

package migrations_test

import (
	"context"
	"database/sql"
	"testing"
)

const themeVersionsVersion = 202612251100

func versionRows(t *testing.T, db *sql.DB, where string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), `SELECT count(*) FROM hatamoto_package_versions WHERE `+where).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

const insertPackage = `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source) VALUES ($1, $2, '1.0.0', '{}', '\x00', $3, 'upload')`

func TestThemeVersionsBackfill(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.UpTo(ctx, themeVersionsVersion-1); err != nil {
		t.Fatalf("up to previous: %v", err)
	}
	mustExec(t, db, insertPackage, "theme", "t1", "aaa")
	mustExec(t, db, insertPackage, "plugin", "p1", "ppp")
	if _, err := p.UpTo(ctx, themeVersionsVersion); err != nil {
		t.Fatalf("up: %v", err)
	}
	if got := versionRows(t, db, `kind = 'theme' AND name = 't1' AND sha256 = 'aaa'`); got != 1 {
		t.Errorf("theme backfill rows = %d, want 1", got)
	}
	if got := versionRows(t, db, `kind = 'plugin'`); got != 0 {
		t.Errorf("plugin rows = %d, want 0", got)
	}
}

func TestThemeVersionsCapture(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	if _, err := provider(t, db).UpTo(ctx, themeVersionsVersion); err != nil {
		t.Fatalf("up: %v", err)
	}
	want := func(n int, why string) {
		t.Helper()
		if got := versionRows(t, db, `kind = 'theme'`); got != n {
			t.Fatalf("%s: theme version rows = %d, want %d", why, got, n)
		}
	}
	mustExec(t, db, insertPackage, "theme", "t2", "bbb")
	want(1, "insert")
	mustExec(t, db, `UPDATE hatamoto_packages SET sha256 = 'ccc', version = '1.1.0' WHERE name = 't2'`)
	want(2, "sha change")
	if got := versionRows(t, db, `sha256 = 'bbb' AND version = '1.0.0'`); got != 1 {
		t.Errorf("the first version was not kept as installed")
	}
	mustExec(t, db, `UPDATE hatamoto_packages SET enabled = false WHERE name = 't2'`)
	want(2, "enabled flip")
	mustExec(t, db, `DELETE FROM hatamoto_packages WHERE name = 't2'`)
	want(2, "delete")
	mustExec(t, db, insertPackage, "theme", "t2", "bbb")
	want(2, "reinstall of a known sha")
	mustExec(t, db, insertPackage, "plugin", "p1", "ppp")
	mustExec(t, db, `UPDATE hatamoto_packages SET sha256 = 'qqq' WHERE name = 'p1'`)
	if got := versionRows(t, db, `kind = 'plugin'`); got != 0 {
		t.Errorf("plugin rows = %d, want 0", got)
	}
}

func TestThemeVersionsDownUp(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if _, err := p.DownTo(ctx, themeVersionsVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM pg_proc WHERE proname LIKE 'hatamoto_package_version%')
		+ (SELECT count(*) FROM pg_class WHERE relname = 'hatamoto_package_versions')`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("objects left after down: %d (%v)", n, err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

func TestThemeVersionsFunctionNotExecutableByPublic(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.UpTo(ctx, themeVersionsVersion-1); err != nil {
		t.Fatalf("up to previous: %v", err)
	}
	mustExec(t, db, `ALTER DEFAULT PRIVILEGES GRANT EXECUTE ON FUNCTIONS TO PUBLIC`)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	rows, err := db.QueryContext(ctx, `SELECT proname FROM pg_proc
		WHERE proname LIKE 'hatamoto_package_version%' AND pronamespace = 'public'::regnamespace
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
