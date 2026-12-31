//go:build integration

package migrations_test

import (
	"context"
	"testing"
)

const pluginVersionsVersion = 202612311200

func TestPluginVersionsBackfill(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.UpTo(ctx, pluginVersionsVersion-1); err != nil {
		t.Fatalf("up to previous: %v", err)
	}
	mustExec(t, db, insertPackage, "plugin", "p1", "ppp")
	mustExec(t, db, `UPDATE hatamoto_packages SET updated_at = '2026-01-02T03:04:05Z' WHERE name = 'p1'`)
	if got := versionRows(t, db, `kind = 'plugin'`); got != 0 {
		t.Fatalf("plugin rows before the migration = %d, want 0", got)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if got := versionRows(t, db, `kind = 'plugin' AND name = 'p1' AND sha256 = 'ppp' AND created_at = '2026-01-02T03:04:05Z'`); got != 1 {
		t.Errorf("plugin backfill rows = %d, want 1 carrying the package updated_at", got)
	}
}

func TestPluginVersionsCapture(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	if _, err := provider(t, db).Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	want := func(kind string, n int, why string) {
		t.Helper()
		if got := versionRows(t, db, `kind = '`+kind+`'`); got != n {
			t.Fatalf("%s: %s version rows = %d, want %d", why, kind, got, n)
		}
	}
	mustExec(t, db, insertPackage, "plugin", "p2", "bbb")
	want("plugin", 1, "insert")
	mustExec(t, db, `UPDATE hatamoto_packages SET sha256 = 'ccc', version = '1.1.0' WHERE name = 'p2'`)
	want("plugin", 2, "sha change")
	mustExec(t, db, `UPDATE hatamoto_packages SET enabled = false WHERE name = 'p2'`)
	want("plugin", 2, "enabled flip")
	mustExec(t, db, `DELETE FROM hatamoto_packages WHERE name = 'p2'`)
	mustExec(t, db, insertPackage, "plugin", "p2", "bbb")
	want("plugin", 2, "reinstall of a known sha")
	mustExec(t, db, insertPackage, "theme", "t3", "ddd")
	want("theme", 1, "theme still captured")
}

func TestPluginVersionsDownUp(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	mustExec(t, db, insertPackage, "plugin", "p3", "eee")
	if _, err := p.DownTo(ctx, pluginVersionsVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := versionRows(t, db, `kind = 'plugin'`); got != 0 {
		t.Errorf("plugin rows after down = %d, want 0", got)
	}
	mustExec(t, db, insertPackage, "plugin", "p4", "fff")
	if got := versionRows(t, db, `kind = 'plugin'`); got != 0 {
		t.Errorf("plugin insert kept after down: %d rows", got)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_class WHERE relname = 'hatamoto_plugin_snapshots'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("snapshots table left after down: %d (%v)", n, err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

func TestPluginSnapshotsTable(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	if _, err := provider(t, db).Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	const ins = `INSERT INTO hatamoto_plugin_snapshots (plugin, sha256, next_sha256, reason) VALUES ('p', 'a', 'b', $1)`
	for _, reason := range []string{"update", "rollback", "auto_rollback"} {
		if _, err := db.ExecContext(ctx, ins, reason); err != nil {
			t.Errorf("reason %q rejected: %v", reason, err)
		}
	}
	if _, err := db.ExecContext(ctx, ins, "x"); err == nil {
		t.Error("reason 'x' accepted")
	}
}
