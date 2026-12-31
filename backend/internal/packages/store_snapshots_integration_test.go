//go:build integration

package packages

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// snapDataState reads kv, settings and grants of plugin "p" as comparable text.
func snapDataState(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var s string
	err := pool.QueryRow(context.Background(), `SELECT
		COALESCE((SELECT string_agg(key || '=' || value::text || '@' || COALESCE(expires_at::text, '-') || '/' || updated_at::text, ',' ORDER BY key) FROM hatamoto_plugin_kv WHERE plugin = 'p'), 'nokv')
		|| '|' || COALESCE((SELECT settings::text FROM hatamoto_plugin_settings WHERE plugin = 'p'), 'nosettings')
		|| '|' || COALESCE((SELECT permissions::text || COALESCE(mail_per_hour::text, 'nomail') FROM hatamoto_plugin_grants WHERE plugin = 'p'), 'nogrants')`).Scan(&s)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func inTx(t *testing.T, pool *pgxpool.Pool, f func(tx pgx.Tx)) {
	t.Helper()
	if err := pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) error { f(tx); return nil }); err != nil {
		t.Fatal(err)
	}
}

func mustExecPool(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func TestSnapshotRestoresKVSettingsAndGrants(t *testing.T) {
	pool := scratchDB(t)
	ctx := context.Background()
	mustExecPool(t, pool, `INSERT INTO hatamoto_plugin_kv (plugin, key, value, expires_at) VALUES ('p', 'a', '{"n":1}', now() + interval '1 day'), ('p', 'b', '"x"', NULL), ('other', 'a', '1', NULL)`)
	mustExecPool(t, pool, `INSERT INTO hatamoto_plugin_settings (plugin, settings) VALUES ('p', '{"token":"hm-sealed:v1:abc","title":"t"}')`)
	mustExecPool(t, pool, `INSERT INTO hatamoto_plugin_grants (plugin, permissions, mail_per_hour) VALUES ('p', '{kv,db}', 50)`)
	before := snapDataState(t, pool)

	var id int64
	inTx(t, pool, func(tx pgx.Tx) {
		var err error
		if id, err = insertSnapshotTx(ctx, tx, "p", "sha1", "sha2", SnapshotUpdate, ""); err != nil {
			t.Fatal(err)
		}
		if err := setSnapshotSchemaTx(ctx, tx, id, "hm_psnap_9", ""); err != nil {
			t.Fatal(err)
		}
	})

	mustExecPool(t, pool, `DELETE FROM hatamoto_plugin_kv WHERE plugin = 'p' AND key = 'a'`)
	mustExecPool(t, pool, `UPDATE hatamoto_plugin_kv SET value = '"changed"' WHERE plugin = 'p'`)
	mustExecPool(t, pool, `INSERT INTO hatamoto_plugin_kv (plugin, key, value) VALUES ('p', 'new', '2')`)
	mustExecPool(t, pool, `UPDATE hatamoto_plugin_settings SET settings = '{}' WHERE plugin = 'p'`)
	mustExecPool(t, pool, `UPDATE hatamoto_plugin_grants SET permissions = '{kv}', mail_per_hour = NULL WHERE plugin = 'p'`)
	if snapDataState(t, pool) == before {
		t.Fatal("the mutation changed nothing")
	}

	var grants []string
	var had bool
	inTx(t, pool, func(tx pgx.Tx) {
		var err error
		if grants, had, err = restoreDataTx(ctx, tx, id); err != nil {
			t.Fatal(err)
		}
	})
	// updated_at of the settings and grants rows is the restore time; the rest is equal.
	if got := snapDataState(t, pool); got != before {
		t.Fatalf("restored data differs:\nbefore %s\nafter  %s", before, got)
	}
	if !had || !slices.Equal(grants, []string{"kv", "db"}) {
		t.Fatalf("restored grants = %v (had %v)", grants, had)
	}
	var other int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_plugin_kv WHERE plugin = 'other'`).Scan(&other); err != nil || other != 1 {
		t.Fatalf("another plugin's kv rows were touched: %d (%v)", other, err)
	}

	// A snapshot without settings and grants deletes the live rows on restore.
	mustExecPool(t, pool, `DELETE FROM hatamoto_plugin_settings WHERE plugin = 'p'`)
	mustExecPool(t, pool, `DELETE FROM hatamoto_plugin_grants WHERE plugin = 'p'`)
	var empty int64
	inTx(t, pool, func(tx pgx.Tx) {
		var err error
		if empty, err = insertSnapshotTx(ctx, tx, "p", "sha2", "sha3", SnapshotRollback, ""); err != nil {
			t.Fatal(err)
		}
	})
	mustExecPool(t, pool, `INSERT INTO hatamoto_plugin_settings (plugin, settings) VALUES ('p', '{"x":1}')`)
	mustExecPool(t, pool, `INSERT INTO hatamoto_plugin_grants (plugin, permissions) VALUES ('p', '{kv}')`)
	inTx(t, pool, func(tx pgx.Tx) {
		if _, had, err := restoreDataTx(ctx, tx, empty); err != nil || had {
			t.Fatalf("restore empty: had=%v err=%v", had, err)
		}
	})
	if got := snapDataState(t, pool); got == before || !strings.Contains(got, "nosettings|nogrants") {
		t.Fatalf("settings and grants not deleted: %s", got)
	}
}

func TestSnapshotLookups(t *testing.T) {
	pool := scratchDB(t)
	ctx := context.Background()
	st := NewStore(pool)
	insert := func(plugin, sha, next, reason string, age time.Duration) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO hatamoto_plugin_snapshots (plugin, sha256, next_sha256, reason, schema_note, created_at)
			VALUES ($1, $2, $3, $4, 'n', now() - $5::interval) RETURNING id`, plugin, sha, next, reason, age.String()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	if _, err := st.NewestSnapshot(ctx, "p", "a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("NewestSnapshot with none: %v", err)
	}
	old := insert("p", "a", "b", SnapshotUpdate, 3*time.Hour)
	newer := insert("p", "a", "b", SnapshotUpdate, time.Hour)
	if got, err := st.NewestSnapshot(ctx, "p", "a"); err != nil || got.ID != newer || got.SchemaNote != "n" {
		t.Fatalf("NewestSnapshot = %+v, %v (old %d newer %d)", got, err, old, newer)
	}
	all, err := st.Snapshots(ctx, "p")
	if err != nil || len(all) != 2 || all[0].ID != newer {
		t.Fatalf("Snapshots = %+v, %v", all, err)
	}

	since := time.Now().Add(-10 * time.Minute)
	insert("q", "x", "y", SnapshotUpdate, time.Minute)
	if _, ok, err := st.PendingUpdate(ctx, "q", "y", since); err != nil || !ok {
		t.Fatalf("PendingUpdate fresh update: ok=%v err=%v", ok, err)
	}
	if _, ok, _ := st.PendingUpdate(ctx, "q", "other", since); ok {
		t.Fatal("PendingUpdate for another live sha")
	}
	if _, ok, _ := st.PendingUpdate(ctx, "p", "b", since); ok {
		t.Fatal("PendingUpdate outside the window")
	}
	insert("q", "y", "x", SnapshotRollback, 30*time.Second)
	if _, ok, _ := st.PendingUpdate(ctx, "q", "y", since); ok {
		t.Fatal("PendingUpdate after a newer rollback row")
	}
	if _, ok, _ := st.PendingUpdate(ctx, "none", "y", since); ok {
		t.Fatal("PendingUpdate for an unknown plugin")
	}

	insert("r", "a", "b", SnapshotAutoRollback, time.Minute)
	insert("s", "a", "b", SnapshotAutoRollback, 40*24*time.Hour)
	insert("t", "a", "b", SnapshotAutoRollback, 2*time.Hour)
	insert("t", "b", "a", SnapshotUpdate, time.Hour) // newer change makes t's notice stale
	notices, err := st.AutoRollbackNotices(ctx, time.Now().Add(-7*24*time.Hour))
	if err != nil || len(notices) != 1 || notices[0].Plugin != "r" {
		t.Fatalf("AutoRollbackNotices = %+v, %v", notices, err)
	}

	inTx(t, pool, func(tx pgx.Tx) {
		if err := deleteSnapshotsTx(ctx, tx, []int64{old, newer}); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := st.NewestSnapshot(ctx, "p", "a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted snapshots still found: %v", err)
	}
}
