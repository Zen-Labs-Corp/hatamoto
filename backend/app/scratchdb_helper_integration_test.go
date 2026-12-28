//go:build integration

package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestScratchDB_UnreachableNamesDatabaseURL(t *testing.T) {
	_, err := connectScratchAdmin(context.Background(), "postgres://x@127.0.0.1:1/db?connect_timeout=1")
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") || errors.Unwrap(err) == nil {
		t.Fatalf("got %v", err)
	}
}

func TestScratchDB_UnsetSkips(t *testing.T) {
	if scratchSkipMsg != "DATABASE_URL not set — skipping integration test" {
		t.Fatal("skip text changed")
	}
	t.Setenv("DATABASE_URL", "")
	var skipped bool
	t.Run("unset", func(st *testing.T) {
		defer func() { skipped = st.Skipped() }()
		newScratchDatabase(st, "hm_t_")
	})
	if !skipped {
		t.Fatal("not skipped")
	}
}

func TestScratchDB_RetriesObjectInUse(t *testing.T) {
	calls := 0
	exec := func(context.Context, string) error {
		calls++
		if calls == 1 {
			return &pgconn.PgError{Code: "55006"}
		}
		return nil
	}
	if err := createScratchDatabase(context.Background(), exec, "hm_t_x", 5, time.Millisecond); err != nil || calls != 2 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestScratchDB_NoRetryOnOtherErrors(t *testing.T) {
	calls := 0
	exec := func(context.Context, string) error {
		calls++
		return &pgconn.PgError{Code: "42P04"}
	}
	err := createScratchDatabase(context.Background(), exec, "hm_t_x", 5, time.Millisecond)
	var pgErr *pgconn.PgError
	if calls != 1 || !errors.As(err, &pgErr) || pgErr.Code != "42P04" {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestScratchDB_RetryIsBounded(t *testing.T) {
	calls := 0
	exec := func(context.Context, string) error {
		calls++
		return &pgconn.PgError{Code: "55006"}
	}
	err := createScratchDatabase(context.Background(), exec, "hm_t_x", 3, time.Millisecond)
	var pgErr *pgconn.PgError
	if calls != 3 || !errors.As(err, &pgErr) || pgErr.Code != "55006" || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}
