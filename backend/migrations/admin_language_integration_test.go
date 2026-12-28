//go:build integration

package migrations_test

import (
	"context"
	"database/sql"
	"testing"
)

const adminLanguageVersion = 202612291200

func columnCount(t *testing.T, db *sql.DB, table, column string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), `SELECT count(*) FROM information_schema.columns
		WHERE table_name = $1 AND column_name = $2`, table, column).Scan(&n); err != nil {
		t.Fatalf("count %s.%s: %v", table, column, err)
	}
	return n
}

// Both columns appear as NULL on existing rows, Down drops them and Up again
// is clean.
func TestAdminLanguage_UpDown(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.UpTo(ctx, adminLanguageVersion-1); err != nil {
		t.Fatalf("up to previous: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO hatamoto_site_config (id, company_name) VALUES (TRUE, 'Test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatalf("seed site config: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO hatamoto_users (id, email, password_hash, role, name) VALUES (gen_random_uuid(), 'a@example.test', 'x', 'owner', 'A')`); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if _, err := p.UpTo(ctx, adminLanguageVersion); err != nil {
		t.Fatalf("up: %v", err)
	}
	var siteNull, userNull bool
	if err := db.QueryRowContext(ctx, `SELECT admin_language IS NULL FROM hatamoto_site_config WHERE id = TRUE`).Scan(&siteNull); err != nil || !siteNull {
		t.Fatalf("admin_language not NULL: null=%v err=%v", siteNull, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT language IS NULL FROM hatamoto_users WHERE email = 'a@example.test'`).Scan(&userNull); err != nil || !userNull {
		t.Fatalf("language not NULL: null=%v err=%v", userNull, err)
	}
	if _, err := p.DownTo(ctx, adminLanguageVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if n := columnCount(t, db, "hatamoto_site_config", "admin_language") + columnCount(t, db, "hatamoto_users", "language"); n != 0 {
		t.Fatalf("columns after down: %d", n)
	}
	if _, err := p.UpTo(ctx, adminLanguageVersion); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if n := columnCount(t, db, "hatamoto_site_config", "admin_language") + columnCount(t, db, "hatamoto_users", "language"); n != 2 {
		t.Fatalf("columns after up again: %d", n)
	}
}
