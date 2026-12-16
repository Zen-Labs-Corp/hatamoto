//go:build integration

package gallery

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"hatamoto.dev/core/migrations"
)

// scratchLedger migrates an empty database next to DATABASE_URL and returns a ledger on it.
func scratchLedger(t *testing.T) *PGLedger {
	t.Helper()
	_, pool := scratchDB(t)
	return NewPGLedger(pool)
}

// scratchDB migrates an empty database next to DATABASE_URL and returns its URL and a pool.
func scratchDB(t *testing.T) (string, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set, skipping integration test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "hm_gal_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create scratch db: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sqlDB := stdlib.OpenDBFromPool(pool)
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS, goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return u.String(), pool
}

func TestPGLedger_FailedListed_Integration(t *testing.T) {
	ctx := context.Background()
	l := scratchLedger(t)

	ok, err := l.Start(ctx, "fixture-ok", "1.0.0", "core-test")
	if err != nil {
		t.Fatal(err)
	}
	bad, err := l.Start(ctx, "fixture-broken", "0.1.0", "core-test")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Finish(ctx, ok, BuildRow{Status: StatusBuilt, Files: 12, Bytes: 3400, DurationMS: 800}); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 70<<10)
	if err := l.Finish(ctx, bad, BuildRow{Status: StatusFailed, Reasons: []string{`kind "archive": empty`}, Log: long}); err != nil {
		t.Fatal(err)
	}

	failed, err := l.List(ctx, ListFilter{FailedOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(failed) != 1 || failed[0].Theme != "fixture-broken" || failed[0].Status != StatusFailed {
		t.Fatalf("failed rows = %+v", failed)
	}
	if got := failed[0].Reasons; len(got) != 1 || got[0] != `kind "archive": empty` {
		t.Errorf("reasons = %v", got)
	}
	if len(failed[0].Log) != maxLogBytes {
		t.Errorf("log length = %d, want %d", len(failed[0].Log), maxLogBytes)
	}
	if failed[0].FinishedAt == nil {
		t.Error("FinishedAt not set")
	}
	byTheme, err := l.List(ctx, ListFilter{Theme: "fixture-ok"})
	if err != nil || len(byTheme) != 1 || byTheme[0].Files != 12 || byTheme[0].Bytes != 3400 {
		t.Fatalf("theme rows = %+v, err %v", byTheme, err)
	}
}

func TestPGLedger_PublishedDemotesPrevious_Integration(t *testing.T) {
	ctx := context.Background()
	l := scratchLedger(t)
	build := func(version string) {
		id, err := l.Start(ctx, "fixture-ok", version, "core-test")
		if err != nil {
			t.Fatal(err)
		}
		if err := l.Finish(ctx, id, BuildRow{Status: StatusBuilt}); err != nil {
			t.Fatal(err)
		}
	}
	build("1.0.0")
	build("1.1.0")
	now := time.Now().UTC()
	if err := l.Published(ctx, "fixture-ok", "1.0.0", now); err != nil {
		t.Fatal(err)
	}
	if err := l.Published(ctx, "fixture-ok", "1.1.0", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	status := map[string]Status{}
	rows, err := l.List(ctx, ListFilter{Theme: "fixture-ok"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		status[r.Version] = r.Status
	}
	if status["1.0.0"] != StatusBuilt || status["1.1.0"] != StatusPublished {
		t.Fatalf("statuses = %v", status)
	}
	// Rolling back republishes the older build and demotes the newer one.
	if err := l.Published(ctx, "fixture-ok", "1.0.0", now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	rows, _ = l.List(ctx, ListFilter{Theme: "fixture-ok"})
	for _, r := range rows {
		status[r.Version] = r.Status
	}
	if status["1.0.0"] != StatusPublished || status["1.1.0"] != StatusBuilt {
		t.Fatalf("after rollback statuses = %v", status)
	}
	if err := l.Published(ctx, "fixture-ok", "9.9.9", now); err == nil {
		t.Error("publishing an unbuilt version must fail")
	}
}

func TestNopLedger(t *testing.T) {
	var l Ledger = NopLedger{}
	id, err := l.Start(context.Background(), "t", "1", "c")
	if err != nil || id != 0 {
		t.Fatalf("Start = %d, %v", id, err)
	}
	if rows, err := l.List(context.Background(), ListFilter{}); err != nil || rows != nil {
		t.Fatalf("List = %v, %v", rows, err)
	}
}
