package server

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAsOfThemeMemo(t *testing.T) {
	now := asOfTestNow
	m := &asOfThemeMemo{now: func() time.Time { return now }}
	var n int
	resolve := func() asOfTheme { n++; return asOfTheme{Key: "k"} }

	m.get(asOfTestNow, resolve)
	m.get(asOfTestNow, resolve)
	if n != 1 {
		t.Fatalf("resolves within the TTL = %d, want 1", n)
	}
	now = now.Add(asOfThemeTTL + time.Second)
	m.get(asOfTestNow, resolve)
	if n != 2 {
		t.Fatalf("resolves after the TTL = %d, want 2", n)
	}
	m.get(asOfTestNow.Add(-time.Hour), resolve)
	if n != 3 {
		t.Fatalf("resolves for another time = %d, want 3", n)
	}
	for i := range 3 * asOfCacheSize {
		m.get(asOfTestNow.Add(-time.Duration(i+2)*time.Hour), resolve)
	}
	if len(m.entries) > asOfCacheSize {
		t.Fatalf("entries = %d, want <= %d", len(m.entries), asOfCacheSize)
	}
}

func TestAsOfThemeMemoConcurrent(t *testing.T) {
	m := &asOfThemeMemo{}
	var n atomic.Int32
	resolve := func() asOfTheme {
		n.Add(1)
		time.Sleep(50 * time.Millisecond)
		return asOfTheme{Key: "k"}
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.get(asOfTestNow, resolve)
		}()
	}
	wg.Wait()
	if n.Load() != 1 {
		t.Fatalf("resolves = %d, want 1", n.Load())
	}
}

func TestAsOfGateThemeIsMemoized(t *testing.T) {
	g := newTestAsOfGate(nil)
	g.sources = &asOfCache{now: time.Now}
	var n int
	g.themeAt = func(context.Context, time.Time) (asOfTheme, error) {
		n++
		return asOfTheme{Key: "v|x"}, nil
	}
	for range 3 {
		if th := g.theme(context.Background(), asOfTestNow); th.Key != "v|x" {
			t.Fatalf("theme = %+v", th)
		}
	}
	if n != 1 {
		t.Fatalf("themeAt calls = %d, want 1", n)
	}
}

func TestAsOfThemeMemoTransientWithin15s(t *testing.T) {
	const maxTransient = 15 * time.Second
	now := asOfTestNow
	m := &asOfThemeMemo{now: func() time.Time { return now }}
	n := 0
	resolve := func() asOfTheme { n++; return asOfTheme{Key: defaultThemeKey, Transient: true} }
	m.get(asOfTestNow, resolve)
	now = now.Add(maxTransient + time.Second)
	m.get(asOfTestNow, resolve)
	if n != 2 {
		t.Fatalf("transient theme reused after %v (resolves=%d)", maxTransient+time.Second, n)
	}
}
