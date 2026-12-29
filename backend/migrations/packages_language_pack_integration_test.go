//go:build integration

package migrations_test

import (
	"context"
	"testing"
)

const packagesLanguagePackVersion = 202612281300

func TestPackagesLanguagePackKind(t *testing.T) {
	ctx := context.Background()
	db, _ := scratchDB(t)
	p := provider(t, db)
	if _, err := p.UpTo(ctx, packagesLanguagePackVersion-1); err != nil {
		t.Fatalf("up to previous: %v", err)
	}
	if _, err := db.ExecContext(ctx, insertPackage, "language-pack", "en-xa", "aaa"); err == nil {
		t.Fatal("language-pack accepted before the migration")
	}
	if _, err := p.UpTo(ctx, packagesLanguagePackVersion); err != nil {
		t.Fatalf("up: %v", err)
	}
	mustExec(t, db, insertPackage, "language-pack", "en-xa", "aaa")
	for _, k := range []string{"kit", "x"} {
		if _, err := db.ExecContext(ctx, insertPackage, k, "n-"+k, "bbb"); err == nil {
			t.Errorf("kind %q accepted", k)
		}
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_constraint WHERE conrelid = 'hatamoto_packages'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%kind%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("kind CHECK constraints = %d, want 1", n)
	}
	if got := versionRows(t, db, `kind = 'language-pack'`); got != 0 {
		t.Errorf("version rows for a language pack = %d, want 0", got)
	}
	if _, err := p.DownTo(ctx, packagesLanguagePackVersion-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM hatamoto_packages WHERE kind = 'language-pack'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("language-pack rows after down = %d, want 0", n)
	}
	if _, err := db.ExecContext(ctx, insertPackage, "language-pack", "en-xa", "aaa"); err == nil {
		t.Error("language-pack accepted after down")
	}
}
