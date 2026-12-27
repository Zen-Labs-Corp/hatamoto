//go:build integration

package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

const (
	pkgInsertP1 = `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source, enabled) VALUES ('plugin', 'p1', '1', '{}', '\x00', 'p1', 'upload', false)`
	pkgInsertP2 = `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source, enabled) VALUES ('plugin', 'p2', '1', '{}', '\x00', 'p2', 'upload', false)`
	pkgToggleP1 = `UPDATE hatamoto_packages SET enabled = NOT enabled WHERE name = 'p1'`
	pkgToggleP2 = `UPDATE hatamoto_packages SET enabled = NOT enabled WHERE name = 'p2'`

	themeActiveAny  = `kind = 'theme_active' AND object_id = 'site'`
	themeActiveOpen = themeActiveAny + ` AND valid_to IS NULL`
)

// seedPackageConcurrency migrates a scratch DB, installs plugins p1 and p2 and
// activates theme t1, so the open theme_active row exists.
func seedPackageConcurrency(t *testing.T) (*sql.DB, func(version int64)) {
	t.Helper()
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	mustExec(t, db, `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source) VALUES ('theme', 't1', '1.0.0', '{}', '\x00', 'aaa', 'upload')`)
	mustExec(t, db, `UPDATE hatamoto_package_config SET active_theme = 't1'`)
	mustExec(t, db, pkgInsertP1)
	mustExec(t, db, pkgInsertP2)
	if got := histCount(t, db, themeActiveOpen); got != 1 {
		t.Fatalf("open theme_active rows = %d, want 1", got)
	}
	return db, func(version int64) {
		t.Helper()
		if _, err := p.DownTo(ctx, version); err != nil {
			t.Fatalf("down: %v", err)
		}
	}
}

// runTx2 runs sql in a second transaction with a short lock_timeout while tx1
// (already holding its uncommitted write) is open, then commits it.
func runTx2(t *testing.T, db *sql.DB, sqlText string) error {
	t.Helper()
	ctx := context.Background()
	tx2, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx2.Rollback() }()
	mustExec(t, tx2, `SET LOCAL lock_timeout = '2s'`)
	if _, err := tx2.ExecContext(ctx, sqlText); err != nil {
		return err
	}
	return tx2.Commit()
}

// Package writes that leave the active theme alone must not queue behind an
// open writer, whatever that writer is doing.
func TestHistoryPackageConcurrency(t *testing.T) {
	ctx := context.Background()

	for _, c := range []struct{ name, tx1 string }{
		{"two plugins toggled", pkgToggleP1},
		{"plugin install then toggle", `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source, enabled) VALUES ('plugin', 'p3', '1', '{}', '\x00', 'p3', 'upload', false)`},
	} {
		t.Run(c.name, func(t *testing.T) {
			db, _ := seedPackageConcurrency(t)
			before := histCount(t, db, themeActiveAny)
			tx1, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx1.Rollback() }()
			mustExec(t, tx1, c.tx1)
			if err := runTx2(t, db, pkgToggleP2); err != nil {
				t.Fatalf("second package write waited on the first: %v", err)
			}
			if err := tx1.Commit(); err != nil {
				t.Fatal(err)
			}
			if got := histCount(t, db, themeActiveAny); got != before {
				t.Errorf("theme_active rows = %d, want %d (plugin writes add none)", got, before)
			}
		})
	}

	t.Run("plugin toggle behind an uncommitted theme upgrade", func(t *testing.T) {
		db, _ := seedPackageConcurrency(t)
		before := histCount(t, db, themeActiveAny)
		tx1, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx1.Rollback() }()
		mustExec(t, tx1, `UPDATE hatamoto_packages SET version = '1.1.0', sha256 = 'bbb' WHERE name = 't1'`)
		if err := runTx2(t, db, pkgToggleP2); err != nil {
			t.Fatalf("plugin toggle waited on a theme upgrade: %v", err)
		}
		if err := tx1.Commit(); err != nil {
			t.Fatal(err)
		}
		if got := histCount(t, db, themeActiveOpen+` AND snapshot = '{"name":"t1","version":"1.1.0","sha256":"bbb"}'::jsonb`); got != 1 {
			t.Errorf("open theme_active row is not the upgraded snapshot")
		}
		if got := histCount(t, db, themeActiveAny); got != before+1 {
			t.Errorf("theme_active rows = %d, want %d (one per real change)", got, before+1)
		}
	})

	// Control: before the lock-free pre-check the same pair serialises, so the
	// cases above are not vacuous.
	t.Run("control: previous trigger serialises", func(t *testing.T) {
		db, down := seedPackageConcurrency(t)
		down(historyTriggerCostVersion - 1)
		tx1, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx1.Rollback() }()
		mustExec(t, tx1, pkgToggleP1)
		err = runTx2(t, db, pkgToggleP2)
		var pgErr interface{ SQLState() string }
		if !errors.As(err, &pgErr) || pgErr.SQLState() != "55P03" {
			t.Fatalf("previous trigger should hit lock_timeout (55P03), got %v", err)
		}
	})
}
