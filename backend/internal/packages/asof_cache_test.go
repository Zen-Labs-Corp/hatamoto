package packages

import (
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func okResult(fallback string) asOfResult { return asOfResult{fallback: fallback} }

func TestAsOfCacheBoundAndRecency(t *testing.T) {
	c := &asOfCache{}
	builds := map[string]int{}
	get := func(k string) {
		c.get(k, func() asOfResult { builds[k]++; return okResult("") })
	}
	for i := 0; i < 5; i++ {
		get("k" + strconv.Itoa(i))
	}
	if c.len() != asOfEngines {
		t.Fatalf("len = %d, want %d", c.len(), asOfEngines)
	}
	get("k0") // evicted by k4
	if builds["k0"] != 2 {
		t.Errorf("k0 builds = %d, want 2 (evicted, rebuilt)", builds["k0"])
	}
	// k1 was the oldest; touch k2 so k3 becomes the next to go after one more key.
	get("k2")
	get("k5")
	get("k2")
	if builds["k2"] != 1 {
		t.Errorf("k2 builds = %d, want 1 (a hit refreshes recency)", builds["k2"])
	}
}

func TestAsOfCacheTTL(t *testing.T) {
	now := time.Unix(1000, 0)
	c := &asOfCache{now: func() time.Time { return now }}
	n := 0
	build := func() asOfResult { n++; return okResult("") }
	c.get("k", build)
	now = now.Add(asOfEntryTTL - time.Second)
	c.get("k", build)
	if n != 1 {
		t.Fatalf("builds before TTL = %d", n)
	}
	now = now.Add(2 * time.Second)
	c.get("k", build)
	if n != 2 {
		t.Fatalf("builds after TTL = %d, want 2", n)
	}
	if c.len() != 1 {
		t.Fatalf("len = %d, a rebuilt key must replace its entry", c.len())
	}
}

func TestAsOfCacheSingleflight(t *testing.T) {
	c := &asOfCache{}
	var n atomic.Int32
	release := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.get("k", func() asOfResult { n.Add(1); <-release; return okResult("") })
		}()
	}
	time.Sleep(50 * time.Millisecond) // let the callers queue behind the first build
	close(release)
	wg.Wait()
	if n.Load() != 1 {
		t.Fatalf("builds = %d, want 1", n.Load())
	}
}

func TestAsOfCacheNegativeResult(t *testing.T) {
	c := &asOfCache{}
	n := 0
	build := func() asOfResult { n++; return okResult("invalid") }
	for i := 0; i < 3; i++ {
		if r := c.get("k", build); r.ok || r.fallback != "invalid" {
			t.Fatalf("result %+v", r)
		}
	}
	if n != 1 {
		t.Fatalf("builds = %d, want 1 (failures are cached)", n)
	}
}

func TestAsOfKey(t *testing.T) {
	a := asOfKey("t", "s1", []byte(`{"a":1,"b":2}`))
	if a != asOfKey("t", "s1", []byte(`{"b":2,"a":1}`)) {
		t.Error("key order changed the key")
	}
	if asOfKey("t", "s1", nil) != asOfKey("t", "s1", []byte(`{}`)) {
		t.Error("nil and {} differ")
	}
	if asOfKey("t", "s1", nil) != asOfKey("t", "s1", []byte(`null`)) {
		t.Error("null and {} differ")
	}
	if a == asOfKey("t", "s1", []byte(`{"a":1,"b":3}`)) {
		t.Error("a different value gave the same key")
	}
	if a == asOfKey("t", "s2", []byte(`{"a":1,"b":2}`)) {
		t.Error("a different sha gave the same key")
	}
}

func TestAsOfCacheTransientResult(t *testing.T) {
	now := time.Unix(1000, 0)
	c := &asOfCache{now: func() time.Time { return now }}
	builds := map[string]int{}
	get := func(k string, transient bool) {
		c.get(k, func() asOfResult {
			builds[k]++
			return asOfResult{fallback: FallbackInvalid, transient: transient}
		})
	}
	get("t", true)
	get("p", false)
	now = now.Add(asOfTransientTTL - time.Second)
	get("t", true)
	get("p", false)
	if builds["t"] != 1 || builds["p"] != 1 {
		t.Fatalf("builds before the short TTL = %v", builds)
	}
	now = now.Add(2 * time.Second)
	get("t", true)
	get("p", false)
	if builds["t"] != 2 || builds["p"] != 1 {
		t.Fatalf("builds after the short TTL = %v, want only the transient one rebuilt", builds)
	}
}

func TestAsOfCacheTransientResultRetriedWithin15s(t *testing.T) {
	const maxTransient = 15 * time.Second // a failure that may pass is retried within 15 s
	now := time.Unix(1000, 0)
	c := &asOfCache{now: func() time.Time { return now }}
	builds := map[string]int{}
	get := func(k string, transient bool) {
		c.get(k, func() asOfResult {
			builds[k]++
			return asOfResult{fallback: FallbackInvalid, transient: transient}
		})
	}
	get("t", true)
	get("p", false)
	now = now.Add(maxTransient + time.Second)
	get("t", true)
	get("p", false)
	if builds["t"] != 2 {
		t.Fatalf("transient result served %v after it was cached (builds=%v)", maxTransient+time.Second, builds)
	}
	if builds["p"] != 1 {
		t.Fatalf("permanent result rebuilt early: %v", builds)
	}
}

func TestNoteAsOfInvalid(t *testing.T) {
	m := &Manager{}
	boom := errors.New("boom")
	m.NoteAsOfInvalid("", boom)
	if m.asOf.len() != 0 {
		t.Fatal("an empty key must store nothing")
	}
	m.NoteAsOfInvalid("k", boom)
	r, ok := m.asOf.lookup("k")
	if !ok || r.ok || r.fallback != FallbackInvalid || r.transient || !errors.Is(r.err, boom) {
		t.Fatalf("lookup = %+v, %v", r, ok)
	}
}
