//go:build integration

package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	scratchSkipMsg     = "DATABASE_URL not set — skipping integration test"
	scratchCreateTries = 5
	scratchCreateWait  = 200 * time.Millisecond
)

// connectScratchAdmin connects to dsn (DATABASE_URL) with a 15s bound; the
// error names DATABASE_URL.
func connectScratchAdmin(ctx context.Context, dsn string) (*pgx.Conn, error) {
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c, err := pgx.Connect(cctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("DATABASE_URL is set but connecting to Postgres failed (%w); fix it or unset DATABASE_URL to skip", err)
	}
	return c, nil
}

// createScratchDatabase creates database name, retrying only SQLSTATE 55006
// (object in use: another session is connected to the template database; the
// server waits before raising it, so it is not the instant 0.00s failure).
func createScratchDatabase(ctx context.Context, exec func(context.Context, string) error, name string, tries int, wait time.Duration) error {
	var err error
	for i := 1; i <= tries; i++ {
		if err = exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err == nil {
			return nil
		}
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "55006" {
			break
		}
		if i < tries {
			time.Sleep(wait)
		}
	}
	return fmt.Errorf("create database %s on DATABASE_URL: %w", name, err)
}

// newScratchDatabase skips when DATABASE_URL is unset, otherwise creates an
// empty database next to it (retrying a busy template) and drops it on cleanup.
// It returns the scratch DSN and the database name.
func newScratchDatabase(t testing.TB, prefix string) (dsn, name string) {
	t.Helper()
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		t.Skip(scratchSkipMsg)
	}
	ctx := context.Background()
	admin, err := connectScratchAdmin(ctx, base)
	if err != nil {
		t.Fatalf("scratchDB: %v", err)
	}
	name = prefix + uuid.NewString()[:8]
	exec := func(ctx context.Context, sql string) error { _, err := admin.Exec(ctx, sql); return err }
	if err := createScratchDatabase(ctx, exec, name, scratchCreateTries, scratchCreateWait); err != nil {
		admin.Close(ctx)
		t.Fatalf("scratchDB: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(ctx)
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("scratchDB: parse DATABASE_URL: %v", err)
	}
	u.Path = "/" + name
	return u.String(), name
}

// scratchPoolOn opens a pool on database name next to DATABASE_URL's and
// closes it on cleanup.
func scratchPoolOn(t testing.TB, name string) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatalf("scratchDB: %v", err)
	}
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("scratchDB: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}
