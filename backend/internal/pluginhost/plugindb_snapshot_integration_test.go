//go:build integration

package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

var snapMig1 = Migration{Version: 1, Name: "init", Stmts: []string{
	`CREATE TYPE mood AS ENUM ('ok', 'bad')`,
	`CREATE TABLE parent (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, name text NOT NULL, m mood NOT NULL DEFAULT 'ok', n integer GENERATED ALWAYS AS (length(name)) STORED)`,
	`CREATE TABLE child (id serial PRIMARY KEY, parent_id bigint NOT NULL REFERENCES parent (id), note text)`,
	`CREATE VIEW parent_names AS SELECT name FROM parent`,
}}

var snapMig2 = Migration{Version: 2, Name: "more", Stmts: []string{
	`ALTER TABLE parent ADD COLUMN extra text`,
	`CREATE TABLE added (id int)`,
}}

// snapRig is a provisioned plugin "snapx" migrated to version 1 with some rows.
func snapRig(t *testing.T) (*pgRig, context.Context) {
	t.Helper()
	r := newPGRig(t)
	ctx := context.Background()
	if err := r.db.Provision(ctx, "snapx"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.db.Migrate(ctx, "snapx", []Migration{snapMig1}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO parent (name, m) VALUES ('alpha', 'bad'), ('beta', 'ok')`,
		`INSERT INTO child (parent_id, note) VALUES (1, 'one'), (2, 'two')`,
	} {
		if _, err := r.db.Exec(ctx, "snapx", q); err != nil {
			t.Fatal(err)
		}
	}
	return r, ctx
}

// snapState is a comparable picture of the plugin schema: columns, rows, goose versions.
func snapState(t *testing.T, r *pgRig, ctx context.Context) string {
	t.Helper()
	var b strings.Builder
	rows, err := r.pool.Query(ctx, `SELECT c.relname || '.' || a.attname || ':' || format_type(a.atttypid, a.atttypmod)
		FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
		WHERE c.relnamespace = 'plugin_snapx'::regnamespace AND c.relkind IN ('r', 'v') AND a.attnum > 0 AND NOT a.attisdropped
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		b.WriteString(s + "\n")
	}
	rows.Close()
	for _, q := range []string{
		`SELECT id, name, m::text, n FROM parent ORDER BY id`,
		`SELECT id, parent_id, note FROM child ORDER BY id`,
		`SELECT version_id, is_applied FROM goose_db_version ORDER BY id`,
	} {
		res, err := r.db.Query(ctx, "snapx", q)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%v\n", res.Rows)
	}
	return b.String()
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	r, ctx := snapRig(t)
	before := snapState(t, r, ctx)

	note, err := r.db.SnapshotSchema(ctx, "snapx", "hm_psnap_1")
	if err != nil || note != "" {
		t.Fatalf("snapshot: note=%q err=%v", note, err)
	}
	if ok, err := r.db.SnapshotExists(ctx, "hm_psnap_1"); err != nil || !ok {
		t.Fatalf("SnapshotExists = %v, %v", ok, err)
	}
	if got, err := r.db.SnapshotSchemas(ctx, "snapx"); err != nil || !slices.Equal(got, []string{"hm_psnap_1"}) {
		t.Fatalf("SnapshotSchemas = %v, %v", got, err)
	}

	// The plugin moves on: more rows, a deleted row, a new migration.
	if _, err := r.db.Migrate(ctx, "snapx", []Migration{snapMig1, snapMig2}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO parent (name, extra) VALUES ('gamma', 'x')`,
		`DELETE FROM child WHERE id = 1`,
		`INSERT INTO added VALUES (7)`,
	} {
		if _, err := r.db.Exec(ctx, "snapx", q); err != nil {
			t.Fatal(err)
		}
	}
	if snapState(t, r, ctx) == before {
		t.Fatal("the mutation changed nothing")
	}

	if err := r.db.RestoreSchema(ctx, "snapx", "hm_psnap_1", []Migration{snapMig1}); err != nil {
		t.Fatalf("restore: %v", err)
	}
	r.db.ResetPool("snapx")
	if got := snapState(t, r, ctx); got != before {
		t.Fatalf("restored state differs:\n--- before\n%s--- after\n%s", before, got)
	}
	// Sequences continue after the restored maximum, the generated column recomputes, the FK is back.
	if _, err := r.db.Exec(ctx, "snapx", `INSERT INTO parent (name) VALUES ('delta')`); err != nil {
		t.Fatal(err)
	}
	res, err := r.db.Query(ctx, "snapx", `SELECT id, n FROM parent WHERE name = 'delta'`)
	if err != nil || len(res.Rows) != 1 || fmt.Sprint(res.Rows[0]) != "[3 5]" {
		t.Fatalf("after restore insert: %v %v", res, err)
	}
	if _, err := r.db.Exec(ctx, "snapx", `INSERT INTO child (parent_id) VALUES (99)`); err == nil {
		t.Fatal("the foreign key is not enforced after restore")
	}
	// The snapshot is untouched by the restore, so a second restore works too.
	if err := r.db.RestoreSchema(ctx, "snapx", "hm_psnap_1", []Migration{snapMig1}); err != nil {
		t.Fatalf("second restore: %v", err)
	}
}

func TestSnapshotRestoreFailureLeavesLiveSchema(t *testing.T) {
	r, ctx := snapRig(t)
	if _, err := r.db.SnapshotSchema(ctx, "snapx", "hm_psnap_2"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.db.Exec(ctx, "snapx", `INSERT INTO parent (name) VALUES ('later')`); err != nil {
		t.Fatal(err)
	}
	before := snapState(t, r, ctx)
	bad := Migration{Version: 1, Name: "bad", Stmts: []string{`CREATE TABLE broken (id int`}}
	if err := r.db.RestoreSchema(ctx, "snapx", "hm_psnap_2", []Migration{bad}); err == nil {
		t.Fatal("a migration that cannot replay did not fail the restore")
	}
	if got := snapState(t, r, ctx); got != before {
		t.Fatalf("a failed restore changed the live schema:\n%s\nvs\n%s", before, got)
	}
}

func TestSnapshotNotes(t *testing.T) {
	r, ctx := snapRig(t)
	if note, err := r.db.SnapshotSchema(ctx, "ghost", "hm_psnap_3"); err != nil || note != "no database schema" {
		t.Fatalf("unprovisioned plugin: note=%q err=%v", note, err)
	}
	old := snapshotByteCap
	snapshotByteCap = 1
	t.Cleanup(func() { snapshotByteCap = old })
	if note, err := r.db.SnapshotSchema(ctx, "snapx", "hm_psnap_4"); err != nil || note != "too large" {
		t.Fatalf("over the cap: note=%q err=%v", note, err)
	}
	if ok, _ := r.db.SnapshotExists(ctx, "hm_psnap_4"); ok {
		t.Fatal("a schema was created for a note")
	}
	if _, err := r.db.SnapshotSchema(ctx, "snapx", "plugin_snapx"); !errors.Is(err, ErrBadSnapshotSchema) {
		t.Fatalf("a plugin schema name was accepted: %v", err)
	}
}

func TestDropSnapshotSchemaIsIdempotent(t *testing.T) {
	r, ctx := snapRig(t)
	if _, err := r.db.SnapshotSchema(ctx, "snapx", "hm_psnap_5"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := r.db.DropSnapshotSchema(ctx, "snapx", "hm_psnap_5"); err != nil {
			t.Fatalf("drop %d: %v", i, err)
		}
	}
	if ok, _ := r.db.SnapshotExists(ctx, "hm_psnap_5"); ok {
		t.Fatal("the schema is still there")
	}
	if err := r.db.DropSnapshotSchema(ctx, "snapx", "plugin_snapx"); !errors.Is(err, ErrBadSnapshotSchema) {
		t.Fatalf("dropping a plugin schema through the snapshot call: %v", err)
	}
}
