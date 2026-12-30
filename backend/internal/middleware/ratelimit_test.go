package middleware

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"
)

// rlClock is a manually advanced clock for limiter tests.
type rlClock struct{ t time.Time }

func (c *rlClock) now() time.Time          { return c.t }
func (c *rlClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func TestRateLimiterStartsNoGoroutine(t *testing.T) {
	g0 := runtime.NumGoroutine()
	rls := make([]*RateLimiter, 50)
	for i := range rls {
		rls[i] = NewRateLimiter(1, 1)
	}
	g1 := runtime.NumGoroutine()
	if g1-g0 >= 10 {
		t.Fatalf("50 limiters started %d goroutines", g1-g0)
	}
	runtime.KeepAlive(rls)
}

func TestRateLimiterSweepsStaleVisitorsLazily(t *testing.T) {
	clk := &rlClock{t: time.Unix(1_700_000_000, 0)}
	rl := NewRateLimiter(1, 1)
	rl.now = clk.now
	rl.lastSweep = clk.t

	rl.Allow("a")
	clk.advance(4 * time.Minute)
	rl.Allow("b")
	if _, ok := rl.visitors["a"]; ok || len(rl.visitors) != 1 {
		t.Fatalf("stale visitor not swept: %d entries", len(rl.visitors))
	}

	// Within sweepEvery nothing is swept, and a used key is never dropped.
	rl.visitors["c"] = &visitor{lastSeen: clk.t.Add(-time.Hour)}
	clk.advance(30 * time.Second)
	rl.Allow("b")
	if len(rl.visitors) != 2 {
		t.Fatalf("swept again within sweepEvery: %d entries", len(rl.visitors))
	}
}

func TestRateLimiterStopIsSafe(t *testing.T) {
	rl := NewRateLimiter(10, 10)
	rl.Stop()
	rl.Stop()
	if !rl.Allow("x") {
		t.Fatal("Allow refused after Stop")
	}
}

func TestRateLimiterStillLimits(t *testing.T) {
	rl := NewRateLimiter(1, 2)
	for i := 0; i < 2; i++ {
		if !rl.Allow("x") {
			t.Fatalf("request %d of the burst of 2 must pass", i+1)
		}
	}
	if rl.Allow("x") {
		t.Fatal("third immediate request must be refused")
	}
}

// waitFor polls cond until it holds or a second passes.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Second); !cond(); {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestRateLimiterTimerFreesFloodWithoutRequests(t *testing.T) {
	rl := NewRateLimiter(10, 10)
	rl.cleanup, rl.sweepEvery = 10*time.Millisecond, 10*time.Millisecond
	for i := range 100 {
		rl.Allow(string(rune('a' + i)))
	}
	waitFor(t, "stale visitors freed", func() bool {
		rl.mu.Lock()
		defer rl.mu.Unlock()
		return len(rl.visitors) == 0 && !rl.timer.armed
	})
}

func TestRateLimiterNoTimerWhileEmpty(t *testing.T) {
	rl := NewRateLimiter(10, 10)
	if rl.timer.armed || rl.timer.t != nil {
		t.Fatal("timer armed on an empty limiter")
	}
	rl.Allow("x")
	if !rl.timer.armed {
		t.Fatal("timer not armed with a visitor")
	}
	rl.Stop()
	if rl.timer.armed {
		t.Fatal("timer armed after Stop")
	}
	rl.Allow("y")
	if rl.timer.armed {
		t.Fatal("Stop did not keep the timer off")
	}
}

func TestRateLimiterZeroValueClock(t *testing.T) {
	rl := &RateLimiter{visitors: map[string]*visitor{}, rate: 1, burst: 1}
	if !rl.Allow("x") {
		t.Fatal("zero-value limiter refused")
	}
	rl.Stop()
}

// A slow limiter must remember a visitor for its whole refill time: dropping it
// sooner gives a client that spent its burst a fresh one.
func TestRateLimiterKeepsVisitorUntilRefilled(t *testing.T) {
	rl := NewRateLimiter(1.0/60, 10)
	at := time.Now()
	rl.now = func() time.Time { return at }
	for range 10 {
		rl.Allow("a")
	}
	at = at.Add(4 * time.Minute) // past the 3 minute default, before the 10 minute refill
	rl.Allow("b")                // triggers a sweep
	rl.mu.Lock()
	_, kept := rl.visitors["a"]
	rl.mu.Unlock()
	if !kept {
		t.Fatal("visitor forgotten before its bucket refilled")
	}
	if rl.Allow("a") {
		t.Fatal("spent bucket handed out a token after idle-forget")
	}
}

func TestRateLimiterRetryAfterIsTheRefill(t *testing.T) {
	for _, c := range []struct {
		rps  float64
		want string
	}{{1.0 / 60, "60"}, {100, "1"}} {
		rl := NewRateLimiter(c.rps, 1)
		h := rl.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		var rec *httptest.ResponseRecorder
		for range 2 {
			rec = httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = "192.0.2.1:1"
			h.ServeHTTP(rec, req)
		}
		if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != c.want {
			t.Errorf("rps %v: status %d Retry-After %q, want 429 %q", c.rps, rec.Code, rec.Header().Get("Retry-After"), c.want)
		}
	}
}

// With SkipNotModified a 304 does not use a token: a client revalidating a
// cached page stays inside its limit, while 200s still count.
func TestRateLimiterSkipsNotModified(t *testing.T) {
	status := http.StatusNotModified
	h := NewRateLimiter(0.001, 2).SkipNotModified().Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
	}))
	do := func() int {
		req := httptest.NewRequest("GET", "/x", nil)
		req.RemoteAddr = "192.0.2.1:1"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := range 50 {
		if got := do(); got != http.StatusNotModified {
			t.Fatalf("304 %d answered %d", i+1, got)
		}
	}
	status = http.StatusOK
	do()
	do()
	if got := do(); got != http.StatusTooManyRequests {
		t.Fatalf("third 200 = %d, want 429", got)
	}
}

// Without the option a 304 counts like any answer.
func TestRateLimiterCountsNotModifiedByDefault(t *testing.T) {
	h := NewRateLimiter(0.001, 2).Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotModified)
	}))
	var last int
	for range 3 {
		req := httptest.NewRequest("GET", "/x", nil)
		req.RemoteAddr = "192.0.2.1:1"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		last = rec.Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("third 304 = %d, want 429", last)
	}
}
