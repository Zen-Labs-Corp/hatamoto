//go:build integration

package overview

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/migrations"
)

// scratchStore migrates an empty database next to DATABASE_URL and returns a
// store on it plus a way to run SQL.
func scratchStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set, skipping integration test")
	}
	ctx := context.Background()
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	name := "hm_ov_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create scratch db: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	raw, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, raw, migrations.FS, goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	db, err := database.New(ctx, config.DatabaseConfig{URL: u.String(), MaxConnections: 4, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return NewStore(db), raw
}

func newUser(t *testing.T, raw *sql.DB, email string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := raw.Exec(`INSERT INTO hatamoto_users (id, email, role) VALUES ($1, $2, 'editor')`, id, email); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestStoreMarks_Integration(t *testing.T) {
	ctx := context.Background()
	s, raw := scratchStore(t)
	a := newUser(t, raw, "a@example.test")
	b := newUser(t, raw, "b@example.test")
	at := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)

	if err := s.Put(ctx, Mark{UserID: a, Key: "forms:new", Fingerprint: "3|x", State: StateDone, At: at}); err != nil {
		t.Fatal(err)
	}
	// Second Put on the same key upserts.
	if err := s.Put(ctx, Mark{UserID: a, Key: "forms:new", Fingerprint: "4|y", State: StateSnoozed, At: at.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, Mark{UserID: a, Key: "health:Site/Update check", Fingerprint: "ok|off", State: StateSnoozed, At: at}); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, Mark{UserID: b, Key: "forms:new", Fingerprint: "3|x", State: StateDone, At: at}); err != nil {
		t.Fatal(err)
	}

	got, err := s.Marks(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("user a marks = %d, want 2: %+v", len(got), got)
	}
	m := got["forms:new"]
	if m.Fingerprint != "4|y" || m.State != StateSnoozed || !m.At.Equal(at.Add(time.Hour)) || m.UserID != a {
		t.Errorf("upserted mark = %+v", m)
	}
	if gb, _ := s.Marks(ctx, b); len(gb) != 1 || gb["forms:new"].State != StateDone {
		t.Errorf("user b marks = %+v, want only their own done mark", gb)
	}

	if err := s.Delete(ctx, a, "forms:new"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, a, "forms:new"); err != nil {
		t.Errorf("deleting a missing mark: %v", err)
	}
	if got, _ := s.Marks(ctx, a); len(got) != 1 {
		t.Errorf("after delete a has %d marks, want 1", len(got))
	}

	// DeleteKeys removes only the named keys of that user and is idempotent.
	if err := s.DeleteKeys(ctx, a, []string{"health:Site/Update check", "never-marked"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteKeys(ctx, a, nil); err != nil {
		t.Errorf("deleting no keys: %v", err)
	}
	if got, _ := s.Marks(ctx, a); len(got) != 0 {
		t.Errorf("after DeleteKeys a has %d marks, want 0", len(got))
	}
	if gb, _ := s.Marks(ctx, b); len(gb) != 1 {
		t.Errorf("DeleteKeys touched another user: %+v", gb)
	}

	if err := s.Put(ctx, Mark{UserID: a, Key: "x", Fingerprint: "f", State: "bogus", At: at}); err == nil {
		t.Error("an unknown state must be rejected by the table")
	}

	// Dismissed and off marks round-trip Until and Title; a later done clears them.
	c := newUser(t, raw, "c@example.test")
	until := at.Add(90 * 24 * time.Hour)
	if err := s.Put(ctx, Mark{UserID: c, Key: "k1", Fingerprint: "f", State: StateDismissed, At: at, Until: until.In(time.FixedZone("x", 3600)), Title: "First"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, Mark{UserID: c, Key: "k2", Fingerprint: "f", State: StateOff, At: at, Title: "Second"}); err != nil {
		t.Fatal(err)
	}
	gc, err := s.Marks(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if k1 := gc["k1"]; k1.State != StateDismissed || !k1.Until.Equal(until) || k1.Until.Location() != time.UTC || k1.Title != "First" {
		t.Errorf("dismissed mark = %+v", k1)
	}
	if k2 := gc["k2"]; k2.State != StateOff || !k2.Until.IsZero() || k2.Title != "Second" {
		t.Errorf("off mark = %+v", k2)
	}
	if err := s.Put(ctx, Mark{UserID: c, Key: "k1", Fingerprint: "f", State: StateDone, At: at}); err != nil {
		t.Fatal(err)
	}
	if gc, _ = s.Marks(ctx, c); !gc["k1"].Until.IsZero() || gc["k1"].Title != "" {
		t.Errorf("done mark kept Until/Title: %+v", gc["k1"])
	}

	// Deleting the user removes their marks.
	if _, err := raw.Exec(`DELETE FROM hatamoto_users WHERE id = $1`, a); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := raw.QueryRow(`SELECT count(*) FROM hatamoto_overview_marks WHERE user_id = $1`, a).Scan(&n); err != nil || n != 0 {
		t.Errorf("marks after user delete = %d (%v), want 0", n, err)
	}
}
