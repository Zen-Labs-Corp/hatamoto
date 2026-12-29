package oauthhttp

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/mcpoauth"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (f *fakeClock) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

func (f *fakeClock) advance(d time.Duration) {
	f.mu.Lock()
	f.t = f.t.Add(d)
	f.mu.Unlock()
}

func newTestGrace() (*graceCache, *fakeClock) {
	clk := &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	return newGraceCache(clk.now), clk
}

func TestGracePutGetExpiry(t *testing.T) {
	c, clk := newTestGrace()
	k := graceKeyOf("r", uuid.New(), "res")
	c.put(k, mcpoauth.Pair{Access: "a"})
	clk.advance(29 * time.Second)
	if p, ok := c.get(k); !ok || p.Access != "a" {
		t.Fatalf("get at +29s = %v, %v; want hit", p, ok)
	}
	clk.advance(2 * time.Second)
	if _, ok := c.get(k); ok {
		t.Fatal("get at +31s hit; want miss")
	}
	if len(c.m) != 0 {
		t.Fatalf("expired entry kept: %d", len(c.m))
	}
}

func TestGraceKeysDistinct(t *testing.T) {
	c1, c2 := uuid.New(), uuid.New()
	base := graceKeyOf("r", c1, "res")
	if base == graceKeyOf("r", c2, "res") {
		t.Fatal("keys differing only in client collide")
	}
	if base == graceKeyOf("r", c1, "res2") {
		t.Fatal("keys differing only in resource collide")
	}
	if base == graceKeyOf("r2", c1, "res") {
		t.Fatal("keys differing only in token collide")
	}
	if base != graceKeyOf("r", c1, "res") {
		t.Fatal("key not deterministic")
	}
}

func TestGraceDoSingleflight(t *testing.T) {
	c, _ := newTestGrace()
	k := graceKeyOf("r", uuid.New(), "res")
	var calls atomic.Int32
	release := make(chan struct{})
	var wg sync.WaitGroup
	got := make([]string, 10)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := c.do(k, func() (mcpoauth.Pair, error) {
				calls.Add(1)
				<-release
				return mcpoauth.Pair{Access: "shared"}, nil
			})
			if err != nil {
				t.Errorf("do: %v", err)
			}
			got[i] = p.Access
		}()
	}
	time.Sleep(50 * time.Millisecond) // let the callers queue behind the flight
	close(release)
	wg.Wait()
	if n := calls.Load(); n != 1 {
		t.Fatalf("fn called %d times, want 1", n)
	}
	for i, a := range got {
		if a != "shared" {
			t.Fatalf("caller %d got %q", i, a)
		}
	}
	if p, ok := c.get(k); !ok || p.Access != "shared" {
		t.Fatalf("success not cached: %v, %v", p, ok)
	}
}

func TestGraceDoErrorNotCached(t *testing.T) {
	c, _ := newTestGrace()
	k := graceKeyOf("r", uuid.New(), "res")
	want := errors.New("boom")
	if _, err := c.do(k, func() (mcpoauth.Pair, error) { return mcpoauth.Pair{}, want }); !errors.Is(err, want) {
		t.Fatalf("err = %v", err)
	}
	if _, ok := c.get(k); ok {
		t.Fatal("error result cached")
	}
}

func TestGraceCapSweepAndSkip(t *testing.T) {
	c, clk := newTestGrace()
	for i := 0; i < graceMax/2; i++ {
		c.put(graceKeyOf("old", uuid.New(), string(rune(i))), mcpoauth.Pair{})
	}
	clk.advance(time.Minute)
	c.put(graceKeyOf("new", uuid.New(), "x"), mcpoauth.Pair{})
	if len(c.m) != 1 {
		t.Fatalf("sweep left %d entries, want 1", len(c.m))
	}
	for len(c.m) < graceMax {
		c.m[graceKeyOf("fill", uuid.New(), "x")] = graceEntry{until: clk.now().Add(time.Hour)}
	}
	k := graceKeyOf("skipped", uuid.New(), "x")
	c.put(k, mcpoauth.Pair{Access: "s"})
	if _, ok := c.get(k); ok || len(c.m) != graceMax {
		t.Fatalf("full map accepted a put (len %d)", len(c.m))
	}
}

func TestGraceForgetDropsOnlyMatchingGrant(t *testing.T) {
	c, _ := newTestGrace()
	g1, g2 := uuid.New(), uuid.New()
	k1, k2 := graceKeyOf("r1", uuid.New(), "res"), graceKeyOf("r2", uuid.New(), "res")
	c.put(k1, mcpoauth.Pair{GrantID: g1})
	c.put(k2, mcpoauth.Pair{GrantID: g2})
	c.forget([]uuid.UUID{g1})
	if _, ok := c.get(k1); ok {
		t.Error("revoked grant's pair still cached")
	}
	if _, ok := c.get(k2); !ok {
		t.Error("another grant's pair was dropped")
	}
}

func TestGracePutAfterForgetIsSkipped(t *testing.T) {
	c, clk := newTestGrace()
	g := uuid.New()
	k := graceKeyOf("r", uuid.New(), "res")
	c.forget([]uuid.UUID{g})
	clk.advance(mcpoauth.RefreshGrace - time.Second)
	c.put(k, mcpoauth.Pair{GrantID: g})
	if _, ok := c.get(k); ok {
		t.Fatal("a pair of a revoked grant was cached inside the tombstone window")
	}
	clk.advance(2 * time.Second)
	c.put(k, mcpoauth.Pair{GrantID: g})
	if _, ok := c.get(k); !ok {
		t.Fatal("put still refused after the tombstone expired")
	}
}

func TestGraceEvictLeavesNoTombstone(t *testing.T) {
	c, _ := newTestGrace()
	g := uuid.New()
	k1 := graceKeyOf("r1", uuid.New(), "res")
	k2 := graceKeyOf("r2", uuid.New(), "res")
	c.put(k1, mcpoauth.Pair{GrantID: g})
	c.evict([]uuid.UUID{g})
	if _, ok := c.get(k1); ok {
		t.Fatal("evict kept the cached pair")
	}
	c.put(k2, mcpoauth.Pair{GrantID: g})
	if _, ok := c.get(k2); !ok {
		t.Fatal("a new pair of an evicted grant was refused")
	}
}

func TestGraceTombstonesAreSwept(t *testing.T) {
	c, clk := newTestGrace()
	c.forget([]uuid.UUID{uuid.New(), uuid.New()})
	clk.advance(mcpoauth.RefreshGrace + time.Second)
	c.forget([]uuid.UUID{uuid.New()})
	if len(c.gone) != 1 {
		t.Fatalf("tombstones = %d, want 1", len(c.gone))
	}
}
