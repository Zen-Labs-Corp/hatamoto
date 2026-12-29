package entity

import (
	"context"
	"testing"
	"time"

	"hatamoto.dev/core/internal/contentsource"
)

// memoSource is a content source that only memoises.
type memoSource struct{ memo map[string]any }

func (*memoSource) At() (time.Time, bool)  { return time.Time{}, true }
func (*memoSource) ReadOnly() bool         { return true }
func (*memoSource) Relation(string) string { return "" }
func (*memoSource) Tables() []string       { return nil }
func (s *memoSource) Memo(key string, build func() (any, error)) (any, error) {
	if v, ok := s.memo[key]; ok {
		return v, nil
	}
	v, err := build()
	if err != nil {
		return nil, err
	}
	s.memo[key] = v
	return v, nil
}

func TestURLRegistry_AsOfSnapshotBypassesLiveCache(t *testing.T) {
	t.Parallel()
	l := &fakeLister{schemas: []*EntitySchema{schemaWith("page", "")}}
	r := NewURLRegistry(l, nil)
	ctx := contentsource.With(context.Background(), &memoSource{memo: map[string]any{}})

	a, err := r.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if a != b || l.calls != 1 {
		t.Fatalf("as-of snapshot built %d times, same pointer %v; want once", l.calls, a == b)
	}
	if r.snap != nil {
		t.Fatal("as-of snapshot reached the live cache")
	}

	live, err := r.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if l.calls != 2 || r.snap == nil {
		t.Fatalf("live snapshot calls = %d, cached = %v", l.calls, r.snap != nil)
	}
	if live == a {
		t.Fatal("live and as-of snapshots share a pointer")
	}
}

func TestURLRegistry_AsOfDegradedSnapshotNotKept(t *testing.T) {
	t.Parallel()
	l := &fakeLister{schemas: []*EntitySchema{schemaWith("page", "")}}
	r := NewURLRegistry(l, nil)
	r.SetTrailingSlash(func(context.Context) (bool, error) { return false, context.Canceled })
	ctx := contentsource.With(context.Background(), &memoSource{memo: map[string]any{}})

	for i := 1; i <= 2; i++ {
		snap, err := r.Snapshot(ctx)
		if err != nil || !snap.Degraded() {
			t.Fatalf("snapshot = %v, %v; want degraded", snap, err)
		}
		if l.calls != i {
			t.Fatalf("after %d calls lister ran %d times; degraded must not be kept", i, l.calls)
		}
	}
}
