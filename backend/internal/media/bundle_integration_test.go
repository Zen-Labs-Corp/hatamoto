//go:build integration

package media

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBundleStoreRoundTripAndCRCs(t *testing.T) {
	repo := scratchMediaRepo(t)
	bs := NewBundleStore(repo.db)
	bg := context.Background()
	parts := []BundlePart{
		{Bytes: 111, Entries: []BundleEntry{
			{ID: uuid.New(), Key: "k/a", Name: "a.png", Size: 5, Modified: time.Unix(1700000000, 0).UTC()},
			{ID: uuid.New(), Key: "k/b", Name: "b.png", Size: 6, Modified: time.Unix(1700000001, 0).UTC()},
		}},
		{Bytes: 222, Entries: []BundleEntry{{ID: uuid.New(), Key: "k/c", Name: "c.png", Size: 7}}},
	}
	b := &Bundle{ID: uuid.New(), Plugin: "p", Size: "original", Name: "set", Parts: parts, ExpiresAt: time.Now().Add(time.Hour)}
	if err := bs.Create(bg, b); err != nil {
		t.Fatal(err)
	}
	got, err := bs.Get(bg, b.ID)
	if err != nil || got.Plugin != "p" || got.Size != "original" || got.Name != "set" || len(got.Parts) != 2 {
		t.Fatalf("Get = %+v %v", got, err)
	}
	if got.Parts[0].Bytes != 111 || got.Parts[0].Entries[1].Name != "b.png" || !got.Parts[0].Entries[1].Modified.Equal(parts[0].Entries[1].Modified) {
		t.Fatalf("parts = %+v", got.Parts)
	}

	if err := bs.SaveCRCs(bg, b.ID, 0, map[int]uint32{1: 0xdeadbeef}); err != nil {
		t.Fatal(err)
	}
	// A CRC that is stored stays; another entry can be added later.
	if err := bs.SaveCRCs(bg, b.ID, 0, map[int]uint32{0: 7, 1: 99}); err != nil {
		t.Fatal(err)
	}
	got, _ = bs.Get(bg, b.ID)
	e := got.Parts[0].Entries
	if e[1].CRC == nil || *e[1].CRC != 0xdeadbeef || e[0].CRC == nil || *e[0].CRC != 7 || got.Parts[1].Entries[0].CRC != nil {
		t.Fatalf("CRCs = %+v", got.Parts)
	}
	if err := bs.SaveCRCs(bg, b.ID, 5, map[int]uint32{0: 1}); err == nil {
		t.Fatal("a missing part must fail")
	}
	if err := bs.SaveCRCs(bg, uuid.New(), 0, map[int]uint32{0: 1}); !errors.Is(err, ErrBundleNotFound) {
		t.Fatalf("unknown bundle: %v", err)
	}

	// Expired bundles are not returned, and Create clears old ones.
	old := &Bundle{ID: uuid.New(), Plugin: "p", Size: "original", Name: "old", Parts: parts, ExpiresAt: time.Now().Add(-2 * time.Hour)}
	if err := bs.Create(bg, old); err != nil {
		t.Fatal(err)
	}
	if _, err := bs.Get(bg, old.ID); !errors.Is(err, ErrBundleNotFound) {
		t.Fatalf("expired: %v", err)
	}
	fresh := &Bundle{ID: uuid.New(), Plugin: "p", Size: "original", Name: "new", Parts: parts, ExpiresAt: time.Now().Add(time.Hour)}
	if err := bs.Create(bg, fresh); err != nil {
		t.Fatal(err)
	}
	var n int
	conn, _ := repo.db.GetConn(bg)
	defer conn.Release()
	if err := conn.QueryRow(bg, `SELECT count(*) FROM hatamoto_media_bundles WHERE id = $1`, old.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("old bundle rows = %d %v", n, err)
	}
}
