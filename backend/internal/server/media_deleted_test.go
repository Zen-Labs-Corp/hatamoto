package server

import (
	"context"
	"errors"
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

func TestDeletedMediaIndex_Nil(t *testing.T) {
	var x *deletedMediaIndex
	x.invalidate()
	if sp, ok, err := x.lookup(context.Background(), "a/photo.png"); sp != nil || ok || err != nil {
		t.Fatalf("nil index = %v, %v, %v", sp, ok, err)
	}
}
