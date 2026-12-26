package server

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/core/internal/history"
)

var delT0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func delRows() []history.DeletedMediaPath {
	return []history.DeletedMediaPath{
		{Path: "a/photo.png", Original: true, From: delT0, To: delT0.Add(time.Hour)},
		{Path: "a/photo_small.png", From: delT0, To: delT0.Add(time.Hour)},
	}
}

func TestDeletedMediaIndex_Lookup(t *testing.T) {
	x := newDeletedMediaIndex(func(context.Context) ([]history.DeletedMediaPath, error) { return delRows(), nil })
	for p, want := range map[string]bool{
		"a/photo.png":       true,
		"/a/photo.png":      true,
		"a/photo_small.png": true,
		"a/photo_large.png": true, // unlisted regenerated variant
		"a/photo.webp":      true, // same stem
		"a/other.png":       false,
		"b/photo.png":       false,
		"a/photo_x/y.png":   false,
	} {
		if _, ok, err := x.lookup(context.Background(), p); err != nil || ok != want {
			t.Errorf("lookup(%q) = %v, %v; want %v", p, ok, err, want)
		}
	}
}

func TestDeletedMediaIndex_LiveNeverDeleted(t *testing.T) {
	rows := append(delRows(),
		history.DeletedMediaPath{Path: "a/photo_2.png", Original: true, Live: true},
		history.DeletedMediaPath{Path: "a/photo.svg", Original: true, Live: true},
		history.DeletedMediaPath{Path: "a/photo_thumb.svg", Live: true},
		history.DeletedMediaPath{Path: "c/doc.pdf", Original: true, Live: true})
	x := newDeletedMediaIndex(func(context.Context) ([]history.DeletedMediaPath, error) { return rows, nil })
	for p, want := range map[string]bool{
		"a/photo_2.png":     false, // live, would match the stem of the deleted a/photo.png
		"a/photo.svg":       false,
		"a/photo_thumb.svg": false,
		"a/photo_big.svg":   true, // unlisted, under a stem a deleted original owns: fail closed
		"c/doc.pdf":         false,
		"a/photo.png":       true,
		"a/photo_small.png": true,
	} {
		if _, ok, err := x.lookup(context.Background(), p); err != nil || ok != want {
			t.Errorf("lookup(%q) = %v, %v; want %v", p, ok, err, want)
		}
	}
}

func TestDeletedMediaIndex_ContestedStem(t *testing.T) {
	rows := append(delRows(),
		history.DeletedMediaPath{Path: "a/photo.svg", Original: true, Live: true},
		history.DeletedMediaPath{Path: "a/photo_thumb.svg", Live: true})
	x := newDeletedMediaIndex(func(context.Context) ([]history.DeletedMediaPath, error) { return rows, nil })
	for p, want := range map[string]bool{
		"a/photo_large.png": true,
		"a/photo.webp":      true,
		"a/photo_big.svg":   true,
		"a/photo_small.png": true,
		"a/photo.png":       true,
		"a/photo.svg":       false, // listed live
		"a/photo_thumb.svg": false, // listed live
		"a/other_large.png": false,
	} {
		if _, ok, err := x.lookup(context.Background(), p); err != nil || ok != want {
			t.Errorf("lookup(%q) = %v, %v; want %v", p, ok, err, want)
		}
	}
}

func TestDeletedMediaIndex_MergedSpans(t *testing.T) {
	rows := []history.DeletedMediaPath{
		{Path: "x/a.png", Original: true, From: delT0, To: delT0.Add(time.Hour)},
		{Path: "x/a_b.png", Original: true, From: delT0.Add(2 * time.Hour), To: delT0.Add(3 * time.Hour)},
	}
	x := newDeletedMediaIndex(func(context.Context) ([]history.DeletedMediaPath, error) { return rows, nil })
	// stem x/a_b and parent stem x/a both belong to deleted originals
	spans, ok, err := x.lookup(context.Background(), "x/a_b.webp")
	if err != nil || !ok || len(spans) != 2 {
		t.Fatalf("lookup = %v, %v, %v; want 2 merged spans", spans, ok, err)
	}
}

func TestDeletedSpan_Covers(t *testing.T) {
	sp := deletedSpan{from: delT0, to: delT0.Add(time.Hour)}
	for at, want := range map[time.Time]bool{
		delT0.Add(-time.Nanosecond): false,
		delT0:                       true,
		delT0.Add(time.Minute):      true,
		delT0.Add(time.Hour):        false,
	} {
		if got := sp.covers(at); got != want {
			t.Errorf("covers(%v) = %v, want %v", at, got, want)
		}
	}
}

// waitIdle blocks until no load is in flight.
func (x *deletedMediaIndex) waitIdle() {
	x.mu.Lock()
	ld := x.inflight
	x.mu.Unlock()
	if ld != nil {
		<-ld.done
	}
}

func TestDeletedMediaIndex_ReloadAndErrors(t *testing.T) {
	var mu sync.Mutex
	calls, fail := 0, false
	rows := delRows()
	set := func(f func()) { mu.Lock(); f(); mu.Unlock() }
	callCount := func() int { mu.Lock(); defer mu.Unlock(); return calls }
	x := newDeletedMediaIndex(func(context.Context) ([]history.DeletedMediaPath, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if fail {
			return nil, errors.New("down")
		}
		return rows, nil
	})
	var clk struct {
		sync.Mutex
		t time.Time
	}
	clk.t = delT0
	x.now = func() time.Time { clk.Lock(); defer clk.Unlock(); return clk.t }
	advance := func(d time.Duration) { clk.Lock(); clk.t = clk.t.Add(d); clk.Unlock() }
	ctx := context.Background()

	if _, ok, _ := x.lookup(ctx, "a/photo.png"); !ok || callCount() != 1 {
		t.Fatalf("first lookup: ok=%v calls=%d", ok, callCount())
	}
	x.lookup(ctx, "a/photo.png")
	if callCount() != 1 {
		t.Fatalf("a fresh snapshot reloaded: calls=%d", callCount())
	}
	set(func() { rows = nil })
	x.invalidate()
	if _, ok, _ := x.lookup(ctx, "a/photo.png"); ok || callCount() != 2 {
		t.Fatalf("after invalidate: ok=%v calls=%d", ok, callCount())
	}

	set(func() { rows = delRows() })
	x.invalidate()
	x.lookup(ctx, "a/photo.png")
	set(func() { fail = true })
	advance(deletedMediaTTL + time.Second)
	// past the TTL the old snapshot is served at once; the reload runs behind it
	if _, ok, err := x.lookup(ctx, "a/photo.png"); err != nil || !ok {
		t.Fatalf("stale snapshot not kept on a load error: ok=%v err=%v", ok, err)
	}
	x.waitIdle()

	empty := newDeletedMediaIndex(func(context.Context) ([]history.DeletedMediaPath, error) { return nil, errors.New("down") })
	if _, ok, err := empty.lookup(ctx, "a/photo.png"); !errors.Is(err, errDeletedIndexUnavailable) || ok {
		t.Fatalf("no snapshot ever loaded must return the error: ok=%v err=%v", ok, err)
	}
}

type fakeDeletedLoader struct {
	mu    sync.Mutex
	calls int
	rows  []history.DeletedMediaPath
	err   error
	gate  chan struct{} // when non-nil, load blocks until it is closed
}

func (f *fakeDeletedLoader) load(ctx context.Context) ([]history.DeletedMediaPath, error) {
	f.mu.Lock()
	f.calls++
	g, rows, err := f.gate, f.rows, f.err
	f.mu.Unlock()
	if g != nil {
		select {
		case <-g:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return rows, err
}

func (f *fakeDeletedLoader) set(fn func()) { f.mu.Lock(); fn(); f.mu.Unlock() }

func (f *fakeDeletedLoader) callCount() int { f.mu.Lock(); defer f.mu.Unlock(); return f.calls }

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

func (c *testClock) advance(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

func newFakeIndex(rows []history.DeletedMediaPath) (*deletedMediaIndex, *fakeDeletedLoader, *testClock) {
	f := &fakeDeletedLoader{rows: rows}
	clk := &testClock{t: delT0}
	x := newDeletedMediaIndex(f.load)
	x.now = clk.now
	return x, f, clk
}

var liveOnly = []history.DeletedMediaPath{{Path: "a/photo.png", Original: true, Live: true}}

func TestDeletedMediaIndex_FailedReloadAfterInvalidateStaysStale(t *testing.T) {
	x, f, clk := newFakeIndex(liveOnly)
	ctx := context.Background()
	if _, ok, err := x.lookup(ctx, "a/photo.png"); ok || err != nil {
		t.Fatalf("live lookup = %v, %v", ok, err)
	}
	f.set(func() { f.err = errors.New("down") })
	x.invalidate()
	// the clock stays inside the TTL: the stale snapshot must not be trusted
	if _, ok, err := x.lookup(ctx, "a/photo.png"); !errors.Is(err, errDeletedIndexStale) || ok {
		t.Fatalf("after failed reload = %v, %v; want stale", ok, err)
	}
	calls := f.callCount()
	if _, _, err := x.lookup(ctx, "a/photo.png"); !errors.Is(err, errDeletedIndexStale) {
		t.Fatalf("second lookup = %v; want stale", err)
	}
	if f.callCount() != calls {
		t.Fatalf("backoff ignored: calls %d -> %d", calls, f.callCount())
	}
	clk.advance(deletedMediaRetry)
	if _, _, err := x.lookup(ctx, "a/photo.png"); !errors.Is(err, errDeletedIndexStale) {
		t.Fatalf("lookup after retry window = %v; want stale", err)
	}
	if f.callCount() != calls+1 {
		t.Fatalf("calls = %d, want %d", f.callCount(), calls+1)
	}
	f.set(func() { f.err = nil; f.rows = delRows() })
	clk.advance(deletedMediaRetry)
	if _, ok, err := x.lookup(ctx, "a/photo.png"); err != nil || !ok {
		t.Fatalf("after a successful reload = %v, %v; want deleted", ok, err)
	}
}

func TestDeletedMediaIndex_ReloadDoesNotBlock(t *testing.T) {
	x, f, clk := newFakeIndex(delRows())
	ctx := context.Background()
	if _, ok, _ := x.lookup(ctx, "a/photo.png"); !ok {
		t.Fatal("first lookup must find the deleted file")
	}
	first := x.snap.Load().at
	clk.advance(deletedMediaTTL + time.Second)
	gate := make(chan struct{})
	f.set(func() { f.gate = gate })

	lookup := func() {
		t.Helper()
		done := make(chan bool, 1)
		go func() { _, ok, _ := x.lookup(ctx, "a/photo.png"); done <- ok }()
		select {
		case ok := <-done:
			if !ok {
				t.Error("old snapshot answer lost")
			}
		case <-time.After(time.Second):
			t.Fatal("lookup blocked on the reload")
		}
	}
	lookup()
	lookup()
	// the load goroutine may not have reached the loader yet
	for deadline := time.Now().Add(time.Second); f.callCount() < 2 && time.Now().Before(deadline); {
		runtime.Gosched()
	}
	if n := f.callCount(); n != 2 {
		t.Fatalf("calls = %d, want 2 (one load in flight)", n)
	}
	close(gate)
	x.waitIdle()
	if !x.snap.Load().at.After(first) {
		t.Fatal("snapshot not refreshed")
	}
}

func TestDeletedMediaIndex_DirtyWaiterHonoursCtx(t *testing.T) {
	x, f, _ := newFakeIndex(delRows())
	if _, ok, _ := x.lookup(context.Background(), "a/photo.png"); !ok {
		t.Fatal("first lookup must find the deleted file")
	}
	gate := make(chan struct{})
	f.set(func() { f.gate = gate })
	x.invalidate()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, _, err := x.lookup(ctx, "a/photo.png"); done <- err }()
	select {
	case err := <-done:
		if !errors.Is(err, errDeletedIndexStale) {
			t.Fatalf("err = %v, want stale", err)
		}
	case <-time.After(time.Second):
		t.Fatal("waiter ignored its ctx")
	}
	close(gate)
	x.waitIdle()
	if _, ok, err := x.lookup(context.Background(), "a/photo.png"); err != nil || !ok {
		t.Fatalf("after the load = %v, %v", ok, err)
	}
}

func TestDeletedMediaIndex_NeverLoadedVsInvalidated(t *testing.T) {
	x, f, _ := newFakeIndex(nil)
	f.set(func() { f.err = errors.New("down") })
	if _, ok, err := x.lookup(context.Background(), "a/photo.png"); !errors.Is(err, errDeletedIndexUnavailable) || ok {
		t.Fatalf("never loaded = %v, %v", ok, err)
	}
	y, g, _ := newFakeIndex(nil)
	g.set(func() { g.err = errors.New("down") })
	y.invalidate()
	if _, ok, err := y.lookup(context.Background(), "a/photo.png"); !errors.Is(err, errDeletedIndexStale) || ok {
		t.Fatalf("invalidated, never loaded = %v, %v", ok, err)
	}
}

func TestDeletedMediaIndex_Nil(t *testing.T) {
	var x *deletedMediaIndex
	x.invalidate()
	if sp, ok, err := x.lookup(context.Background(), "a/photo.png"); sp != nil || ok || err != nil {
		t.Fatalf("nil index = %v, %v, %v", sp, ok, err)
	}
}

// An invalidate that lands while a load is running: that load read its rows
// before the delete, so it must not count as clean.
func TestDeletedMediaIndex_InvalidateDuringLoadStaysStale(t *testing.T) {
	x, f, clk := newFakeIndex(liveOnly)
	ctx := context.Background()
	if _, ok, err := x.lookup(ctx, "a/photo.png"); ok || err != nil {
		t.Fatalf("live lookup = %v, %v", ok, err)
	}
	clk.advance(deletedMediaTTL + time.Second)
	gate := make(chan struct{})
	f.set(func() { f.gate = gate })
	if _, ok, err := x.lookup(ctx, "a/photo.png"); ok || err != nil {
		t.Fatalf("lookup past the TTL = %v, %v", ok, err)
	}
	// the background load has read the live rows and now blocks on the gate
	for deadline := time.Now().Add(time.Second); f.callCount() < 2 && time.Now().Before(deadline); {
		runtime.Gosched()
	}
	if n := f.callCount(); n != 2 {
		t.Fatalf("calls = %d, want 2 (refresh running)", n)
	}
	f.set(func() { f.rows = delRows() })
	x.invalidate()
	done := make(chan bool, 1)
	go func() { _, ok, _ := x.lookup(ctx, "a/photo.png"); done <- ok }()
	close(gate)
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("deleted file served: the load that predates the invalidate counted as clean")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiter never returned")
	}
	x.waitIdle()
	if n := f.callCount(); n != 3 {
		t.Fatalf("calls = %d, want 3 (a fresh load after the invalidate)", n)
	}
	if _, ok, err := x.lookup(ctx, "a/photo.png"); err != nil || !ok {
		t.Fatalf("further lookup = %v, %v; want deleted", ok, err)
	}
	if n := f.callCount(); n != 3 {
		t.Fatalf("calls = %d, want 3 (snapshot clean, no reload)", n)
	}
}
