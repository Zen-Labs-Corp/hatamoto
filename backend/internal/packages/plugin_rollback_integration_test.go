//go:build integration

package packages

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/sdk"
)

// migrationTags is the second migration of capa 2.0.0: a new table and a new column.
var migrationTags = map[string][]byte{
	"migrations/002_tags.sql": []byte("-- +goose Up\nCREATE TABLE tags (id serial primary key, label text);\nINSERT INTO tags (label) VALUES ('seed');\nALTER TABLE notes ADD COLUMN tag text;\n"),
}

// capaV is rig.plugin(version) plus extra files.
func (r *rig) capaV(version string, extra map[string][]byte) map[string][]byte {
	files := r.plugin(version)
	for k, v := range extra {
		files[k] = v
	}
	return files
}

// installCapa publishes capa at version and installs it from the registry, as
// the admin's update does, granting grant.
func (r *rig) installCapa(version string, extra map[string][]byte, grant []string) *Installed {
	r.t.Helper()
	r.publish(KindPlugin, r.capaV(version, extra), &r.key)
	out, err := r.mgr.InstallFromRegistry(context.Background(), KindPlugin, "capa", InstallRequest{Grant: grant})
	if err != nil {
		r.t.Fatalf("install capa %s: %v", version, err)
	}
	if out.RolledBack != nil {
		r.t.Fatalf("install capa %s was rolled back: %+v", version, out.RolledBack)
	}
	return out
}

func (r *rig) capaSHA() string {
	r.t.Helper()
	row, err := r.mgr.Store().Get(context.Background(), KindPlugin, "capa")
	if err != nil {
		r.t.Fatal(err)
	}
	return row.SHA256
}

func (r *rig) capaStatus() pluginhost.Status {
	r.t.Helper()
	for _, st := range r.rt.Statuses() {
		if st.Name == "capa" {
			return st
		}
	}
	r.t.Fatal("capa is not known to the runtime")
	return pluginhost.Status{}
}

// asPluginRole runs fn in a transaction as the role that owns plugin_capa.
func asPluginRole(t *testing.T, pool *pgxpool.Pool, fn func(ctx context.Context, tx pgx.Tx) error) {
	t.Helper()
	ctx := context.Background()
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var role string
		if err := tx.QueryRow(ctx, `SELECT pg_get_userbyid(nspowner) FROM pg_namespace WHERE nspname = $1`, pluginhost.SchemaName("capa")).Scan(&role); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SET LOCAL ROLE `+pgx.Identifier{role}.Sanitize()); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func execAsPluginRole(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	asPluginRole(t, pool, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, sql)
		return err
	})
}

// schemaState is the structure and data of plugin_capa: columns, index names,
// goose versions and every row of every table.
func schemaState(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var sb strings.Builder
	asPluginRole(t, pool, func(ctx context.Context, tx pgx.Tx) error {
		schema := pluginhost.SchemaName("capa")
		var cols, idx, goose string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(string_agg(table_name || '.' || column_name || ':' || data_type, ', ' ORDER BY table_name, ordinal_position), '')
			FROM information_schema.columns WHERE table_schema = $1`, schema).Scan(&cols); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT COALESCE(string_agg(indexname, ', ' ORDER BY indexname), '') FROM pg_indexes WHERE schemaname = $1`, schema).Scan(&idx); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT COALESCE(string_agg(version_id || ':' || is_applied, ', ' ORDER BY id), '') FROM `+schema+`.goose_db_version`).Scan(&goose); err != nil {
			return err
		}
		fmt.Fprintf(&sb, "columns: %s\nindexes: %s\ngoose: %s\n", cols, idx, goose)
		rows, err := tx.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = $1 AND tablename <> 'goose_db_version' ORDER BY 1`, schema)
		if err != nil {
			return err
		}
		var tables []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return err
			}
			tables = append(tables, n)
		}
		rows.Close()
		for _, tb := range tables {
			var data string
			if err := tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text), '[]')::text FROM `+schema+`.`+pgx.Identifier{tb}.Sanitize()+` x`).Scan(&data); err != nil {
				return err
			}
			fmt.Fprintf(&sb, "rows %s: %s\n", tb, data)
		}
		return nil
	})
	return sb.String()
}

// dataState is the kv rows, the raw settings row and the grants row of capa.
func dataState(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	ctx := context.Background()
	var kv, settings, grants string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('key', key, 'value', value) ORDER BY key), '[]')::text
		FROM hatamoto_plugin_kv WHERE plugin = 'capa'`).Scan(&kv); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT COALESCE((SELECT settings::text FROM hatamoto_plugin_settings WHERE plugin = 'capa'), 'none')`).Scan(&settings); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT COALESCE((SELECT array_to_string(permissions, ',') FROM hatamoto_plugin_grants WHERE plugin = 'capa'), 'none')`).Scan(&grants); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("kv: %s\nsettings: %s\ngrants: %s\n", kv, settings, grants)
}

func (r *rig) putCapaData(note, kvKey, setting string) {
	r.t.Helper()
	ctx := context.Background()
	execAsPluginRole(r.t, r.pool, `INSERT INTO `+pluginhost.SchemaName("capa")+`.notes (body) VALUES ('`+note+`')`)
	if _, err := r.pool.Exec(ctx, `INSERT INTO hatamoto_plugin_kv (plugin, key, value) VALUES ('capa', $1, '"x"'::jsonb)
		ON CONFLICT (plugin, key) DO UPDATE SET value = EXCLUDED.value`, kvKey); err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `INSERT INTO hatamoto_plugin_settings (plugin, settings) VALUES ('capa', jsonb_build_object('mode', $1::text))
		ON CONFLICT (plugin) DO UPDATE SET settings = EXCLUDED.settings`, setting); err != nil {
		r.t.Fatal(err)
	}
}

// pluginRollbackAudit returns one detail key of the newest package.rollback row
// of capa, and how many such rows exist.
func (r *rig) pluginRollbackAudit(key string) (string, int) {
	r.t.Helper()
	ctx := context.Background()
	var n int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_admin_audit WHERE action = 'package.rollback' AND target = 'plugin:capa'`).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	var v string
	if n > 0 {
		if err := r.pool.QueryRow(ctx, `SELECT COALESCE(detail->>$1, '') FROM hatamoto_admin_audit WHERE action = 'package.rollback' AND target = 'plugin:capa' ORDER BY id DESC LIMIT 1`, key).Scan(&v); err != nil {
			r.t.Fatal(err)
		}
	}
	return v, n
}

func (r *rig) wantCapaLoaded() {
	r.t.Helper()
	if st := r.capaStatus(); !st.Loaded || st.Error != "" || st.DataError != "" {
		r.t.Fatalf("capa status: %+v", st)
	}
}

// updatedCapa installs 1.0.0 with data, then 2.0.0 (a new migration, more
// grants) with more data. It returns the states before and after the update
// and the two archive hashes.
type updatedCapa struct {
	sha1, sha2 string
	s1, d1     string // version 1 as the update found it
	s2, d2     string // version 2 after its own writes
}

func (r *rig) updateCapa() updatedCapa {
	r.t.Helper()
	var u updatedCapa
	r.installCapa("1.0.0", nil, []string{sdk.PermKV, sdk.PermDB})
	r.wantCapaLoaded()
	u.sha1 = r.capaSHA()
	r.putCapaData("v1 note", "k1", "one")
	u.s1, u.d1 = schemaState(r.t, r.pool), dataState(r.t, r.pool)
	r.installCapa("2.0.0", migrationTags, []string{sdk.PermKV, sdk.PermDB, sdk.PermLog})
	r.wantCapaLoaded()
	u.sha2 = r.capaSHA()
	execAsPluginRole(r.t, r.pool, `INSERT INTO `+pluginhost.SchemaName("capa")+`.tags (label) VALUES ('v2 tag')`)
	r.putCapaData("v2 note", "k2", "two")
	u.s2, u.d2 = schemaState(r.t, r.pool), dataState(r.t, r.pool)
	return u
}

func (r *rig) wantState(label, schema, data string) {
	r.t.Helper()
	if got := schemaState(r.t, r.pool); got != schema {
		r.t.Fatalf("%s: schema state differs\n got: %s\nwant: %s", label, got, schema)
	}
	if got := dataState(r.t, r.pool); got != data {
		r.t.Fatalf("%s: data state differs\n got: %s\nwant: %s", label, got, data)
	}
}

func TestPluginRollbackRestoresData(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	u := r.updateCapa()
	if u.s1 == u.s2 || u.d1 == u.d2 {
		t.Fatal("the update changed nothing")
	}
	vs, err := r.mgr.PluginVersions(ctx, "capa")
	if err != nil || len(vs) != 2 {
		t.Fatalf("versions: %v %+v", err, vs)
	}
	for _, v := range vs {
		if v.SHA256 == u.sha1 && v.SnapshotAt.IsZero() {
			t.Fatalf("version 1 shows no data snapshot: %+v", v)
		}
	}
	if err := r.mgr.RollbackPlugin(ctx, "capa", u.sha1, PluginRollbackOptions{}); err != nil {
		t.Fatal(err)
	}
	if r.capaSHA() != u.sha1 {
		t.Fatal("version 1 is not live")
	}
	r.wantCapaLoaded()
	r.wantState("after rollback", u.s1, u.d1)
	if v, n := r.pluginRollbackAudit("snapshot"); n != 1 || v != "restored" {
		t.Fatalf("audit snapshot = %q (%d rows)", v, n)
	}
	if v, _ := r.pluginRollbackAudit("auto"); v != "false" {
		t.Fatalf("audit auto = %q", v)
	}
	if got := r.mgr.Grants.Granted("capa"); len(got) != 2 {
		t.Fatalf("in-memory grants not restored: %v", got)
	}
}

func TestPluginRollbackOfRollback(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	u := r.updateCapa()
	if err := r.mgr.RollbackPlugin(ctx, "capa", u.sha1, PluginRollbackOptions{}); err != nil {
		t.Fatal(err)
	}
	r.wantState("after rollback", u.s1, u.d1)
	if err := r.mgr.RollbackPlugin(ctx, "capa", u.sha2, PluginRollbackOptions{}); err != nil {
		t.Fatal(err)
	}
	if r.capaSHA() != u.sha2 {
		t.Fatal("version 2 is not live again")
	}
	r.wantCapaLoaded()
	r.wantState("after rolling forward", u.s2, u.d2)
}

func TestPluginRollbackNoSnapshot(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	u := r.updateCapa()
	if _, err := r.pool.Exec(ctx, `DELETE FROM hatamoto_plugin_snapshots WHERE plugin = 'capa' AND sha256 = $1`, u.sha1); err != nil {
		t.Fatal(err)
	}
	if err := r.mgr.RollbackPlugin(ctx, "capa", u.sha1, PluginRollbackOptions{}); !errors.Is(err, ErrNoSnapshot) {
		t.Fatalf("rollback without a snapshot = %v, want ErrNoSnapshot", err)
	}
	if r.capaSHA() != u.sha2 {
		t.Fatal("a refused rollback changed the live version")
	}
	r.wantState("after the refusal", u.s2, u.d2)
	chk, err := r.mgr.CheckPluginRollback(ctx, "capa", u.sha1)
	if err != nil || chk.HasSnapshot || chk.Refused != "" {
		t.Fatalf("check: %v %+v", err, chk)
	}

	if err := r.mgr.RollbackPlugin(ctx, "capa", u.sha1, PluginRollbackOptions{AllowNoSnapshot: true}); err != nil {
		t.Fatal(err)
	}
	if r.capaSHA() != u.sha1 {
		t.Fatal("version 1 is not live")
	}
	r.wantCapaLoaded()
	// The archive went back; the schema stays on the newer version.
	if got := schemaState(t, r.pool); got != u.s2 {
		t.Fatalf("schema changed without a snapshot:\n got: %s\nwant: %s", got, u.s2)
	}
	if v, _ := r.pluginRollbackAudit("snapshot"); v != "none" {
		t.Fatalf("audit snapshot = %q", v)
	}
}

func TestPluginKeepsThreeVersions(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	var shas []string
	for i := 1; i <= 5; i++ {
		r.installCapa(fmt.Sprintf("%d.0.0", i), nil, []string{sdk.PermKV, sdk.PermDB})
		shas = append(shas, r.capaSHA())
	}
	rows, err := r.mgr.Store().Versions(ctx, KindPlugin, "capa")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, v := range rows {
		got = append(got, v.Version)
	}
	if want := "5.0.0 4.0.0 3.0.0"; strings.Join(got, " ") != want {
		t.Fatalf("kept versions = %v, want %s", got, want)
	}
	snaps, err := r.mgr.Store().Snapshots(ctx, "capa")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	withSchema := 0
	for _, s := range snaps {
		if s.SHA256 != shas[2] && s.SHA256 != shas[3] {
			t.Fatalf("snapshot of a version that is not kept: %+v", s)
		}
		if seen[s.SHA256] {
			t.Fatalf("two snapshots of one version: %+v", s)
		}
		seen[s.SHA256] = true
		if s.SchemaName != "" {
			withSchema++
		}
	}
	if len(snaps) != 2 || withSchema != 2 {
		t.Fatalf("snapshots = %d (%d with a schema), want 2 and 2", len(snaps), withSchema)
	}
	var schemas int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM pg_namespace WHERE nspname LIKE 'hm\_psnap\_%'`).Scan(&schemas); err != nil {
		t.Fatal(err)
	}
	if schemas != withSchema {
		t.Fatalf("%d snapshot schemas for %d snapshot rows", schemas, withSchema)
	}
}

func TestPluginUninstallDropsSnapshots(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	var roleLike string
	if err := r.pool.QueryRow(ctx, `SELECT 'hm\_p\_' || left(id, 8) || '\_%' FROM hatamoto_instance`).Scan(&roleLike); err != nil {
		t.Fatal(err)
	}
	r.updateCapa()
	if err := r.mgr.Uninstall(ctx, KindPlugin, "capa", UninstallOpts{DropData: true}); err != nil {
		t.Fatal(err)
	}
	var rows, schemas, roles int
	if err := r.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM hatamoto_plugin_snapshots WHERE plugin = 'capa'),
		(SELECT count(*) FROM pg_namespace WHERE nspname LIKE 'hm\_psnap\_%'),
		(SELECT count(*) FROM pg_roles WHERE rolname LIKE $1)`, roleLike).Scan(&rows, &schemas, &roles); err != nil {
		t.Fatal(err)
	}
	if rows != 0 || schemas != 0 || roles != 0 {
		t.Fatalf("after uninstall: %d snapshot rows, %d snapshot schemas, %d roles", rows, schemas, roles)
	}
}

// tooLargeSnapshots reports every plugin schema as over the snapshot cap, as
// pluginhost.PluginDB does (TestSnapshotNotes covers the cap itself).
type tooLargeSnapshots struct{ DataSnapshotter }

func (tooLargeSnapshots) SnapshotSchema(context.Context, string, string) (string, error) {
	return "too large", nil
}

func TestPluginRollbackSnapshotWithoutSchemaCopyIsNoSnapshot(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.mgr.Snapshots = tooLargeSnapshots{r.mgr.Snapshots}
	u := r.updateCapa()
	vs, err := r.mgr.PluginVersions(ctx, "capa")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		if v.SHA256 == u.sha1 && !v.SnapshotAt.IsZero() {
			t.Fatalf("a snapshot without a schema copy shows a data date: %+v", v)
		}
	}
	c, err := r.mgr.CheckPluginRollback(ctx, "capa", u.sha1)
	if err != nil || c.HasSnapshot || c.SchemaNote != "too large" {
		t.Fatalf("check = %+v, %v", c, err)
	}
	if err := r.mgr.RollbackPlugin(ctx, "capa", u.sha1, PluginRollbackOptions{}); !errors.Is(err, ErrNoSnapshot) {
		t.Fatalf("rollback = %v, want ErrNoSnapshot", err)
	}
	if r.capaSHA() != u.sha2 {
		t.Fatal("the rollback changed the live version")
	}
}

// TestPluginVersionsMigrationDownDropsSnapshotSchemas runs the Down section of
// the migration inside a transaction it rolls back: the previous binary cannot
// back up or uninstall plugins while an hm_psnap_* schema exists.
func TestPluginVersionsMigrationDownDropsSnapshotSchemas(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.updateCapa()
	count := `SELECT count(*) FROM pg_namespace WHERE nspname LIKE 'hm\_psnap\_%'`
	var before int
	if err := r.pool.QueryRow(ctx, count).Scan(&before); err != nil || before == 0 {
		t.Fatalf("no snapshot schema to drop: %d, %v", before, err)
	}
	file, err := os.ReadFile("../../migrations/202612311200_plugin_versions.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, down, ok := strings.Cut(string(file), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section")
	}
	down = strings.NewReplacer("-- +goose StatementBegin", "", "-- +goose StatementEnd", "").Replace(down)
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, down); err != nil {
		t.Fatalf("down: %v", err)
	}
	var after int
	if err := tx.QueryRow(ctx, count).Scan(&after); err != nil || after != 0 {
		t.Fatalf("snapshot schemas left after Down: %d, %v", after, err)
	}
}
