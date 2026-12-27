//go:build integration

package migrations_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"hatamoto.dev/core/migrations"
)

const historyMediaTrgmVersion = 202612281000

// The media reference trigram indexes are created by the migration and removed
// by its Down, which leaves the extension installed:
// DATABASE_URL=... go test -tags=integration ./migrations -run HistoryMediaTrgm
func TestHistoryMediaTrgm_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set — skipping integration test")
	}
	ctx := context.Background()

	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	dbName := "hm_trgm_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+dbName); err != nil {
		t.Fatalf("create scratch db: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)") })

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + dbName
	sqlDB, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	prov, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prov.UpTo(ctx, historyMediaTrgmVersion-1); err != nil {
		t.Fatalf("up to previous: %v", err)
	}
	// Pretend the baseline table was analysed as huge: the boot migration must
	// not build its index (the history one, a new table, still is).
	if _, err := sqlDB.ExecContext(ctx, `UPDATE pg_class SET reltuples = 5000000 WHERE oid = 'hatamoto_entity_versions'::regclass`); err != nil {
		t.Fatalf("fake reltuples: %v", err)
	}
	if _, err := prov.UpByOne(ctx); err != nil {
		t.Fatalf("up (large table): %v", err)
	}

	count := func(q string) int {
		t.Helper()
		var n int
		if err := sqlDB.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	const idx = `SELECT count(*) FROM pg_indexes WHERE indexname IN
		('hatamoto_history_snapshot_trgm_idx', 'hatamoto_entity_versions_attributes_trgm_idx')`
	if n := count(idx); n != 1 {
		t.Fatalf("after up on a large table: %d trigram indexes, want 1 (history only)", n)
	}
	if n := count(`SELECT count(*) FROM pg_indexes WHERE indexname = 'hatamoto_entity_versions_attributes_trgm_idx'`); n != 0 {
		t.Fatal("large entity_versions table got a boot-time trigram index")
	}

	if _, err := prov.DownTo(ctx, historyMediaTrgmVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, `UPDATE pg_class SET reltuples = -1 WHERE oid = 'hatamoto_entity_versions'::regclass`); err != nil {
		t.Fatalf("reset reltuples: %v", err)
	}
	if _, err := prov.Up(ctx); err != nil {
		t.Fatalf("up (small table): %v", err)
	}
	if n := count(idx); n != 2 {
		t.Fatalf("after up on a small table: %d trigram indexes, want 2", n)
	}

	if _, err := prov.DownTo(ctx, historyMediaTrgmVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if n := count(idx); n != 0 {
		t.Fatalf("after down: %d trigram indexes, want 0", n)
	}
	if n := count(`SELECT count(*) FROM pg_extension WHERE extname = 'pg_trgm'`); n != 1 {
		t.Fatalf("pg_trgm installed after down = %d, want 1", n)
	}
}
