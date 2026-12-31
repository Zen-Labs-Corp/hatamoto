//go:build integration

package media

import (
	"bytes"
	"context"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

// The access index over a real database: levels are stored and looked up by
// original and variant path, public removes the row, deleting the item cascades,
// and ungated lookups after the first load run no query.
func TestAccessIndexPostgres(t *testing.T) {
	repo := scratchMediaRepo(t)
	svc := NewService(repo, Config{UploadDir: t.TempDir(), BaseURL: "/media", MaxSizeMB: 20}, quiet())
	bg := context.Background()
	png := pngBytes(t, 8, 8)
	m, err := svc.Upload(bg, nil, bytes.NewReader(png), "a.png", "", int64(len(png)))
	if err != nil {
		t.Fatal(err)
	}
	const variant = "2026/01/variant_thumb.png"
	if _, err := repo.db.Pool().Exec(bg, `UPDATE hatamoto_media SET variants = $2 WHERE id = $1`,
		m.ID, `[{"name":"thumb","path":"`+variant+`","width":4,"height":4}]`); err != nil {
		t.Fatal(err)
	}

	loads := 0
	x := NewAccessIndex(repo.db, false)
	inner := x.load
	x.load = func(ctx context.Context) ([]gatedRow, error) { loads++; return inner(ctx) }

	if err := x.Set(bg, m.ID, entity.Access{Level: entity.LevelMembers}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{m.StoragePath, variant} {
		g, ok, err := x.Lookup(bg, p)
		if err != nil || !ok || g.ID != m.ID || g.Access.Level != entity.LevelMembers {
			t.Fatalf("Lookup(%q) = %+v %v %v", p, g, ok, err)
		}
	}

	if err := x.Set(bg, m.ID, entity.Access{Level: entity.LevelTiers, Tiers: []string{"gold"}}); err != nil {
		t.Fatal(err)
	}
	if a, err := x.Get(bg, m.ID); err != nil || a.Level != entity.LevelTiers || len(a.Tiers) != 1 || a.Tiers[0] != "gold" {
		t.Fatalf("Get = %+v %v", a, err)
	}

	if err := x.Set(bg, m.ID, entity.Access{Level: entity.LevelPublic}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := x.Lookup(bg, m.StoragePath); err != nil || ok {
		t.Fatalf("public item still gated: %v %v", ok, err)
	}
	var n int
	count := func() int {
		if err := repo.db.Pool().QueryRow(bg, `SELECT count(*) FROM hatamoto_media_access`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count() != 0 {
		t.Fatal("public must remove the row")
	}

	before := loads
	for range 5 {
		if _, ok, err := x.Lookup(bg, "2026/01/ungated.png"); err != nil || ok {
			t.Fatalf("ungated lookup: %v %v", ok, err)
		}
	}
	if loads != before {
		t.Errorf("ungated lookups ran %d queries, want 0", loads-before)
	}

	if err := x.Set(bg, m.ID, entity.Access{Level: entity.LevelPaid}); err != nil {
		t.Fatal(err)
	}
	if count() != 1 {
		t.Fatal("row missing")
	}
	if err := svc.Delete(bg, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Purge(bg, m.ID); err != nil {
		t.Fatal(err)
	}
	if count() != 0 {
		t.Error("deleting the item must remove its access row")
	}
}
