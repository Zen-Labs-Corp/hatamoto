package agents

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func newMemo() map[string]*uuid.UUID { return map[string]*uuid.UUID{} }

func TestResolvePaths_DistinctOnce(t *testing.T) {
	id := uuid.New()
	calls := map[string]int{}
	b := &AttributionBackfill{resolve: func(_ context.Context, p string) (*uuid.UUID, int) {
		calls[lookupKey(p)]++
		if lookupKey(p) == "/a" {
			return &id, 200
		}
		return nil, 404
	}}
	memo, st := newMemo(), &AttributionStats{}
	for range 3 { // batches repeat paths within one run
		mapped, ids, misses, err := b.resolvePaths(context.Background(), []string{"/a", "/a/", "/b", "/"}, memo, st)
		if err != nil {
			t.Fatal(err)
		}
		if len(mapped) != 2 || len(ids) != 2 || len(misses) != 2 {
			t.Fatalf("mapped=%v misses=%v", mapped, misses)
		}
	}
	for p, n := range calls {
		if n != 1 {
			t.Errorf("%q looked up %d times", p, n)
		}
	}
	if st.Lookups != 3 || len(calls) != 3 {
		t.Errorf("lookups=%d calls=%v", st.Lookups, calls)
	}
}

func TestResolvePaths_SkipsImpossible(t *testing.T) {
	calls := 0
	b := &AttributionBackfill{resolve: func(context.Context, string) (*uuid.UUID, int) {
		calls++
		return nil, 404
	}}
	in := []string{"/.env", "/zone2/.env", "/.git/config", "/x.php", "/a.png", "/wp-content/x", "/wp-admin", "/a?x=1", "/a#b", "rel", "/robots.txt"}
	st := &AttributionStats{}
	_, _, misses, err := b.resolvePaths(context.Background(), in, newMemo(), st)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || len(misses) != len(in) || st.Skipped != len(in) {
		t.Errorf("calls=%d misses=%d skipped=%d", calls, len(misses), st.Skipped)
	}
	// Real pages still resolve.
	id := uuid.New()
	b.resolve = func(context.Context, string) (*uuid.UUID, int) { return &id, 200 }
	mapped, _, _, _ := b.resolvePaths(context.Background(), []string{"/post/x.html", "/wp-admin-guide"}, newMemo(), st)
	if len(mapped) != 2 {
		t.Errorf("mapped=%v", mapped)
	}
}

func TestResolvePaths_MemoBounded(t *testing.T) {
	b := &AttributionBackfill{resolve: func(context.Context, string) (*uuid.UUID, int) { return nil, 404 }}
	memo := newMemo()
	for i := range attributionMemoMax {
		memo[string(rune('a'))+uuid.NewString()+string(rune(i%10+'0'))] = nil
	}
	if _, _, _, err := b.resolvePaths(context.Background(), []string{"/new"}, memo, &AttributionStats{}); err != nil {
		t.Fatal(err)
	}
	if len(memo) != attributionMemoMax {
		t.Errorf("memo grew to %d", len(memo))
	}
}
