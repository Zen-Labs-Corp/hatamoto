//go:build integration

package migrations_test

import (
	"context"
	"strings"
	"testing"
)

// TestBranchMergeMigration checks the widened status check, the active-name index and the new nullable columns.
func TestBranchMergeMigration(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.UpTo(ctx, 202612301600); err != nil {
		t.Fatalf("up to the previous migration: %v", err)
	}
	var names []string
	rows, err := db.QueryContext(ctx, `SELECT conname FROM pg_constraint WHERE conrelid = 'hatamoto_branches'::regclass AND contype = 'c' AND conname LIKE '%status%'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	_ = rows.Close()
	if len(names) != 1 || names[0] != "hatamoto_branches_status_check" {
		t.Fatalf("status check constraint names = %v, want [hatamoto_branches_status_check]", names)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	exec := func(q string, args ...any) error {
		_, err := db.ExecContext(ctx, q, args...)
		return err
	}
	must := func(q string, args ...any) {
		t.Helper()
		if err := exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	must(`INSERT INTO hatamoto_branches (name, status) VALUES ('Review me', 'in_review')`)
	if err := exec(`INSERT INTO hatamoto_branches (name, status) VALUES ('Bogus', 'bogus')`); err == nil {
		t.Fatal("status 'bogus' was accepted")
	}
	// An open and an in-review branch cannot share a name, whatever the case.
	must(`INSERT INTO hatamoto_branches (name) VALUES ('A')`)
	err = exec(`INSERT INTO hatamoto_branches (name, status) VALUES ('a', 'in_review')`)
	if err == nil || !strings.Contains(err.Error(), "hatamoto_branches_active_name") {
		t.Fatalf("in_review 'a' next to open 'A': err = %v, want hatamoto_branches_active_name", err)
	}
	// A merged branch may share the name of an active one.
	must(`INSERT INTO hatamoto_branches (name, status, merged_at) VALUES ('a', 'merged', now())`)

	for _, col := range []string{"merged_by", "undone_at", "review_requested_by", "review_requested_at", "review_note"} {
		var nullable string
		if err := db.QueryRowContext(ctx, `SELECT is_nullable FROM information_schema.columns
			WHERE table_name = 'hatamoto_branches' AND column_name = $1`, col).Scan(&nullable); err != nil {
			t.Fatalf("column %s: %v", col, err)
		}
		if nullable != "YES" {
			t.Errorf("column %s is not nullable", col)
		}
	}
}
