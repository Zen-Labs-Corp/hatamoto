package agents

import (
	"context"
	"sync"
	"testing"
	"time"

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

func TestResolvePaths_Sequential(t *testing.T) {
	var mu sync.Mutex
	inflight, peak := 0, 0
	b := &AttributionBackfill{resolve: func(context.Context, string) (*uuid.UUID, int) {
		mu.Lock()
		inflight++
		peak = max(peak, inflight)
		mu.Unlock()
		time.Sleep(time.Millisecond)
		mu.Lock()
		inflight--
		mu.Unlock()
		return nil, 404
	}}
	paths := []string{"/a", "/b", "/c", "/d", "/e"}
	if _, _, _, err := b.resolvePaths(context.Background(), paths, newMemo(), &AttributionStats{}); err != nil {
		t.Fatal(err)
	}
	if peak != 1 {
		t.Errorf("max in flight = %d", peak)
	}
}

func yieldingBackfill(busy func() bool, calls *int) *AttributionBackfill {
	return &AttributionBackfill{
		resolve: func(context.Context, string) (*uuid.UUID, int) { *calls++; return nil, 404 },
		busy:    busy, pause: time.Millisecond, wait: 5 * time.Millisecond, budget: 8 * time.Millisecond,
	}
}

func TestResolvePaths_YieldsWhileBusy(t *testing.T) {
	polls, calls := 0, 0
	b := yieldingBackfill(func() bool { polls++; return polls <= 3 }, &calls)
	st := &AttributionStats{}
	if _, _, _, err := b.resolvePaths(context.Background(), []string{"/a"}, newMemo(), st); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || st.Yielded != 3*time.Millisecond {
		t.Errorf("calls=%d yielded=%v", calls, st.Yielded)
	}
}

func TestResolvePaths_YieldBounded(t *testing.T) {
	calls := 0
	b := yieldingBackfill(func() bool { return true }, &calls)
	st := &AttributionStats{}
	if _, _, _, err := b.resolvePaths(context.Background(), []string{"/a", "/b", "/c"}, newMemo(), st); err != nil {
		t.Fatal(err)
	}
	// 5 ms for the first lookup, 3 ms left of the run budget for the second, none after.
	if calls != 3 || st.Yielded != 8*time.Millisecond {
		t.Errorf("calls=%d yielded=%v", calls, st.Yielded)
	}
}

func TestResolvePaths_YieldCancelled(t *testing.T) {
	calls := 0
	b := yieldingBackfill(func() bool { return true }, &calls)
	b.pause, b.wait, b.budget = time.Hour, time.Hour, time.Hour
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, _, _, err := b.resolvePaths(ctx, []string{"/a"}, newMemo(), &AttributionStats{})
	if err == nil || calls != 0 {
		t.Errorf("err=%v calls=%d", err, calls)
	}
}
