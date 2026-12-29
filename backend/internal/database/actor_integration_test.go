//go:build integration

package database

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func actorTestDB(t *testing.T) (*DB, context.Context) {
	t.Helper()
	dsn := os.Getenv("HATAMOTO_TEST_DB_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("HATAMOTO_TEST_DB_URL not set")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	ctx := context.Background()
	db, err := NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db, ctx
}

func readActor(ctx context.Context, tx pgx.Tx) (string, error) {
	var v *string
	if err := tx.QueryRow(ctx, "SELECT current_setting('hatamoto.actor', true)").Scan(&v); err != nil {
		return "", err
	}
	if v == nil {
		return "", nil
	}
	return *v, nil
}

func TestActor_WithTxStampsAndDoesNotLeak(t *testing.T) {
	db, ctx := actorTestDB(t)
	id := uuid.New()
	err := db.WithTx(WithUser(ctx, id), func(tx pgx.Tx) error {
		got, err := readActor(ctx, tx)
		if err != nil {
			return err
		}
		if got != id.String() {
			t.Fatalf("actor in tx = %q, want %s", got, id)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Same single-connection pool: a later tx must see no actor.
	err = db.WithTx(ctx, func(tx pgx.Tx) error {
		got, err := readActor(ctx, tx)
		if err != nil {
			return err
		}
		if got != "" {
			t.Fatalf("actor leaked: %q", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestActor_ExecAsWithoutUserIsPlainExec(t *testing.T) {
	db, ctx := actorTestDB(t)
	conn, err := db.GetConn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	tag, err := ExecAs(ctx, conn, "SELECT 1")
	if err != nil {
		t.Fatal(err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("rows = %d", tag.RowsAffected())
	}
	var v *string
	if err := conn.QueryRow(ctx, "SELECT current_setting('hatamoto.actor', true)").Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != nil && *v != "" {
		t.Fatalf("actor set: %q", *v)
	}
}

func TestActor_QueryRowAsStamps(t *testing.T) {
	db, ctx := actorTestDB(t)
	read := func(dst **string) func(pgx.Row) error {
		return func(r pgx.Row) error { return r.Scan(dst) }
	}
	const q = `SELECT current_setting('hatamoto.actor', true)`

	id := uuid.New()
	var got *string
	if err := QueryRowAs(WithUser(ctx, id), db.Pool(), read(&got), q); err != nil {
		t.Fatal(err)
	}
	if got == nil || *got != id.String() {
		t.Fatalf("actor with user = %v, want %s", got, id)
	}

	got = nil
	if err := QueryRowAs(context.Background(), db.Pool(), read(&got), q); err != nil {
		t.Fatal(err)
	}
	if got != nil && *got != "" {
		t.Fatalf("actor without user = %q, want none", *got)
	}

	var n int
	err := QueryRowAs(WithUser(ctx, id), db.Pool(), func(r pgx.Row) error { return r.Scan(&n) }, `SELECT 1 WHERE false`)
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("err = %v, want pgx.ErrNoRows", err)
	}
}
