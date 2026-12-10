package media

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
)

type fakeAccess struct {
	rows   []gatedRow
	err    error
	loads  int
	stored map[uuid.UUID][]byte
	now    time.Time
}

func (f *fakeAccess) index(offSite bool) *AccessIndex {
	f.stored = map[uuid.UUID][]byte{}
	f.now = time.Unix(1000, 0)
	return &AccessIndex{
		offSite: offSite,
		now:     func() time.Time { return f.now },
		load: func(context.Context) ([]gatedRow, error) {
			f.loads++
			return f.rows, f.err
		},
		store: func(_ context.Context, id uuid.UUID, acc []byte) error {
			if acc == nil {
				delete(f.stored, id)
			} else {
				f.stored[id] = acc
			}
			return nil
		},
	}
}

func gatedItem(id uuid.UUID, access string) gatedRow {
	return gatedRow{
		ID: id, Access: []byte(access), StoragePath: "2026/05/abc123.jpg",
		Paths: []string{"2026/05/abc123.jpg", "2026/05/abc123_thumb.jpg"},
	}
}

func TestAccessIndexLookup(t *testing.T) {
	id := uuid.New()
	f := &fakeAccess{rows: []gatedRow{gatedItem(id, `{"level":"members"}`)}}
	x := f.index(false)
	ctx := context.Background()
	for _, rel := range []string{
		"2026/05/abc123.jpg",        // original
		"2026/05/abc123_thumb.jpg",  // listed variant
		"2026/05/abc123_large.avif", // regenerated variant, not listed
		"2026/05/abc123.webp",       // same stem
		"2026/05/../05/abc123.jpg",  // cleaned
	} {
		g, ok, err := x.Lookup(ctx, rel)
		if err != nil || !ok || g.ID != id || g.Access.Level != entity.LevelMembers {
			t.Errorf("Lookup(%q) = %+v %v %v", rel, g, ok, err)
		}
	}
	for _, rel := range []string{"2026/05/other.jpg", "2026/05/abc1234.jpg", "2026/06/abc123.jpg", "abc123.jpg", "2026/05/abc_thumb.jpg"} {
		if _, ok, err := x.Lookup(ctx, rel); ok || err != nil {
			t.Errorf("Lookup(%q) gated=%v err=%v, want ungated", rel, ok, err)
		}
	}
	if f.loads != 1 {
		t.Errorf("loads = %d, want 1", f.loads)
	}
}

func TestAccessIndexUnknownAccessIsGated(t *testing.T) {
	id := uuid.New()
	f := &fakeAccess{rows: []gatedRow{gatedItem(id, `{"level":"vip"}`)}}
	x := f.index(false)
	g, ok, err := x.Lookup(context.Background(), "2026/05/abc123.jpg")
	if err != nil || !ok || g.Access.Level != entity.LevelUnknown {
		t.Fatalf("got %+v %v %v", g, ok, err)
	}
}

func TestAccessIndexLoadFailure(t *testing.T) {
	ctx := context.Background()
	f := &fakeAccess{rows: []gatedRow{gatedItem(uuid.New(), `"members"`)}}
	x := f.index(false)

	f.err = errors.New("db down")
	if _, _, err := x.Lookup(ctx, "a.jpg"); err == nil {
		t.Fatal("no snapshot and a load error must fail")
	}
	f.err = nil
	if _, ok, err := x.Lookup(ctx, "2026/05/abc123.jpg"); err != nil || !ok {
		t.Fatalf("recovered lookup: %v %v", ok, err)
	}

	// dirty + load error: fail closed.
	x.Invalidate()
	f.err = errors.New("db down")
	if _, _, err := x.Lookup(ctx, "a.jpg"); err == nil {
		t.Fatal("dirty snapshot and a load error must fail")
	}
	f.err = nil
	if _, _, err := x.Lookup(ctx, "a.jpg"); err != nil {
		t.Fatalf("after recovery: %v", err)
	}

	// clean snapshot past its TTL: a failed refresh keeps it, retried at most once a second.
	f.now = f.now.Add(accessIndexTTL + time.Second)
	f.err = errors.New("db down")
	loads := f.loads
	for range 3 {
		if _, ok, err := x.Lookup(ctx, "2026/05/abc123.jpg"); err != nil || !ok {
			t.Fatalf("stale snapshot not kept: %v %v", ok, err)
		}
	}
	if f.loads != loads+1 {
		t.Errorf("refresh attempts = %d, want 1", f.loads-loads)
	}
	f.now = f.now.Add(2 * time.Second)
	_, _, _ = x.Lookup(ctx, "a.jpg")
	if f.loads != loads+2 {
		t.Errorf("no retry after a second: %d", f.loads-loads)
	}
}

func TestAccessIndexSet(t *testing.T) {
	ctx := context.Background()
	id := uuid.New()
	f := &fakeAccess{}
	x := f.index(false)
	if err := x.Set(ctx, id, entity.Access{Level: entity.LevelTiers, Tiers: []string{"gold", "silver"}}); err != nil {
		t.Fatal(err)
	}
	if got := string(f.stored[id]); got != `{"level":"tiers","tiers":["gold","silver"]}` {
		t.Errorf("stored %s", got)
	}
	if err := x.Set(ctx, id, entity.Access{Level: entity.LevelMembers}); err != nil || string(f.stored[id]) != `{"level":"members"}` {
		t.Errorf("members: %v %s", err, f.stored[id])
	}
	if err := x.Set(ctx, id, entity.Access{Level: entity.LevelPublic}); err != nil || len(f.stored) != 0 {
		t.Errorf("public must delete the row: %v %v", err, f.stored)
	}
	for _, bad := range []entity.Access{{Level: entity.LevelUnknown}, {Level: entity.LevelTiers}, {Level: entity.LevelTiers, Tiers: []string{"Bad Slug"}}} {
		if err := x.Set(ctx, id, bad); err == nil {
			t.Errorf("Set(%+v) accepted", bad)
		}
	}

	// Set invalidates: the next lookup reloads.
	f.rows = []gatedRow{gatedItem(id, `{"level":"paid"}`)}
	f.loads = 0
	_, _, _ = x.Lookup(ctx, "a.jpg")
	_ = x.Set(ctx, id, entity.Access{Level: entity.LevelPaid})
	_, _, _ = x.Lookup(ctx, "a.jpg")
	if f.loads != 2 {
		t.Errorf("loads = %d, want 2", f.loads)
	}
}

func TestAccessIndexSetOffSite(t *testing.T) {
	f := &fakeAccess{}
	x := f.index(true)
	id := uuid.New()
	if err := x.Set(context.Background(), id, entity.Access{Level: entity.LevelMembers}); !errors.Is(err, ErrGatedOffSite) {
		t.Fatalf("err = %v", err)
	}
	if err := x.Set(context.Background(), id, entity.Access{Level: entity.LevelPublic}); err != nil {
		t.Fatalf("public on off-site must work: %v", err)
	}
}

func TestAccessIndexGetAndNil(t *testing.T) {
	ctx := context.Background()
	id := uuid.New()
	f := &fakeAccess{rows: []gatedRow{gatedItem(id, `{"level":"paid"}`)}}
	x := f.index(false)
	if a, err := x.Get(ctx, id); err != nil || a.Level != entity.LevelPaid {
		t.Errorf("Get = %+v %v", a, err)
	}
	if a, err := x.Get(ctx, uuid.New()); err != nil || a.Level != entity.LevelPublic {
		t.Errorf("Get other = %+v %v", a, err)
	}
	if !x.GatedURL(ctx, "https://example.com/media/2026/05/abc123.jpg") || !x.GatedURL(ctx, "/media/2026/05/abc123_x.avif") {
		t.Error("GatedURL missed a gated file")
	}
	if x.GatedURL(ctx, "/media/other.jpg") || x.GatedURL(ctx, "https://cdn.example.com/x/abc123.jpg") {
		t.Error("GatedURL over-matched")
	}
	var nilx *AccessIndex
	if _, ok, err := nilx.Lookup(ctx, "a.jpg"); ok || err != nil {
		t.Error("nil index must gate nothing")
	}
	if nilx.GatedURL(ctx, "/media/a.jpg") || nilx.OffSite() {
		t.Error("nil index")
	}
	if nilx.Set(ctx, id, entity.Access{Level: entity.LevelMembers}) == nil {
		t.Error("nil Set must fail")
	}
	f.err = errors.New("down")
	x.Invalidate()
	if !x.GatedURL(ctx, "/media/a.jpg") {
		t.Error("lookup error must count as gated")
	}
}

func TestServedOffSite(t *testing.T) {
	for _, c := range []struct {
		base, public string
		off          bool
	}{
		{"", "", false},
		{"/media", "", false},
		{"/media/", "https://example.com", false},
		{"https://example.com/media", "https://example.com", false},
		{"https://example.com/media/", "https://example.com/", false},
		{"https://example.com/media", "", true},
		{"https://cdn.example.com/media", "https://example.com", true},
		{"https://example.com/files", "https://example.com", true},
		{"https://bucket.example.net", "https://example.com", true},
		{"/other", "https://example.com", true},
	} {
		if got := ServedOffSite(c.base, c.public); got != c.off {
			t.Errorf("ServedOffSite(%q, %q) = %v, want %v", c.base, c.public, got, c.off)
		}
	}
}
