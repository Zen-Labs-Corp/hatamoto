//go:build integration

package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestDropRemovesSnapshotSchemas(t *testing.T) {
	r, ctx := snapRig(t)
	for _, name := range []string{"hm_psnap_11", "hm_psnap_12"} {
		if note, err := r.db.SnapshotSchema(ctx, "snapx", name); err != nil || note != "" {
			t.Fatalf("snapshot %s: note=%q err=%v", name, note, err)
		}
	}
	if err := r.db.Drop(ctx, "snapx"); err != nil {
		t.Fatalf("Drop with snapshot schemas present: %v", err)
	}
	var left int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM pg_namespace WHERE nspname LIKE 'hm\_psnap\_%' OR nspname = 'plugin_snapx'`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("schemas left after Drop: %d (%v)", left, err)
	}
	var role int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM pg_roles WHERE rolname LIKE 'hm\_p\_%\_snapx'`).Scan(&role); err != nil || role != 0 {
		t.Fatalf("role left after Drop: %d (%v)", role, err)
	}
}

func TestIsMigrationFailure(t *testing.T) {
	r := newPGRig(t)
	ctx := context.Background()
	if err := r.db.Provision(ctx, "migfail"); err != nil {
		t.Fatal(err)
	}
	_, err := r.db.Migrate(ctx, "migfail", []Migration{{Version: 1, Name: "bad", Stmts: []string{`CREATE TABLE t (id int)`, `CREATE TABLE t (id int)`}}})
	if err == nil {
		t.Fatal("a failing migration did not fail")
	}
	if !IsMigrationFailure(err.Error()) {
		t.Errorf("a migration failure is not recognised: %v", err)
	}
	if IsMigrationFailure(fmt.Errorf("%w: cannot connect", ErrRoleUnavailable).Error()) {
		t.Error("a role error is taken for a migration failure")
	}
	if IsMigrationFailure(errors.New("plugin database not provisioned").Error()) || IsMigrationFailure("") {
		t.Error("an unrelated error is taken for a migration failure")
	}
}
