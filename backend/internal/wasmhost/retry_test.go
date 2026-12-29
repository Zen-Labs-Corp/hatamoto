package wasmhost

import (
	"context"
	"sync/atomic"
	"testing"

	extism "github.com/extism/go-sdk"

	"hatamoto.dev/sdk"
)

// A filter that traps on a pooled instance is run once more on a new one: the
// trapped instance is dropped and the caller gets the answer. An action has side
// effects and a route may have them, so those are not run twice, unless the
// caller says the call is safe to repeat.
func TestTrapIsRetriedOnceWhereRepeatingIsSafe(t *testing.T) {
	h := newHost(t)
	load(t, h, "flaky", sdk.Limits{HookTimeoutsMS: timeouts(2000, "filter_trap_on_reuse", "on_trap_on_reuse", "route_trap_on_reuse")})
	p := (*h.reg.Load())["flaky"]
	var runs atomic.Int32
	p.beforeCall = func(*extism.Plugin) { runs.Add(1) }

	// Filter: the first call is fine, the second reaches the pooled instance
	// that now traps, the retry runs on a new one.
	for i := range 2 {
		runs.Store(0)
		if out, err := call(h, "flaky", "filter_trap_on_reuse", ""); err != nil || out != "ok" {
			t.Fatalf("filter call %d: %q %v, want the answer", i+1, out, err)
		}
	}
	if runs.Load() != 2 {
		t.Fatalf("second filter call ran the guest %d times, want 2 (trap, retry)", runs.Load())
	}
	if got := h.Discarded("flaky"); got != 1 {
		t.Fatalf("discarded %d instances, want the trapped one", got)
	}

	// Action: the trapped call is an error, not repeated.
	call(h, "flaky", "on_trap_on_reuse", "") // first call on the pooled instance
	runs.Store(0)
	if _, err := call(h, "flaky", "on_trap_on_reuse", ""); err == nil {
		t.Fatal("a trapped action was repeated and passed")
	}
	if runs.Load() != 1 {
		t.Fatalf("action ran %d times, want 1", runs.Load())
	}

	// Route: not repeated by default, repeated when the caller marks it safe.
	call(h, "flaky", "route_trap_on_reuse", "")
	runs.Store(0)
	if _, err := call(h, "flaky", "route_trap_on_reuse", ""); err == nil || runs.Load() != 1 {
		t.Fatalf("unmarked route: err=%v runs=%d, want a failure after one run", err, runs.Load())
	}
	call(h, "flaky", "route_trap_on_reuse", "") // pool a used instance again
	runs.Store(0)
	out, err := h.Call(WithRetrySafe(context.Background()), "flaky", "route_trap_on_reuse", nil)
	if err != nil || string(out) != "ok" || runs.Load() != 2 {
		t.Fatalf("safe route: %q %v runs=%d, want the answer after a retry", out, err, runs.Load())
	}
}

// The retry is one retry: a guest that traps every time costs two runs, and a
// timeout (a hang, not a throw) is not retried at all. Only the outcome is held
// against the breaker: a trap the retry cured is not a failure.
func TestRetryIsBoundedAndSkipsTimeouts(t *testing.T) {
	h := newHost(t)
	m := hookManifest("broken", sdk.Limits{HookTimeoutsMS: timeouts(200, "filter_jsonld_enrich")}, map[string]string{"mode": "panic"})
	if err := h.load(context.Background(), m, hostileWasm); err != nil {
		t.Fatal(err)
	}
	var runs atomic.Int32
	(*h.reg.Load())["broken"].beforeCall = func(*extism.Plugin) { runs.Add(1) }
	if _, err := call(h, "broken", "filter_jsonld_enrich", ""); err == nil {
		t.Fatal("a guest that always traps passed")
	}
	if runs.Load() != 2 {
		t.Fatalf("always-trapping filter ran %d times, want 2", runs.Load())
	}

	loop := hookManifest("hang", sdk.Limits{HookTimeoutsMS: timeouts(200, "filter_jsonld_enrich")}, map[string]string{"mode": "loop"})
	if err := h.load(context.Background(), loop, hostileWasm); err != nil {
		t.Fatal(err)
	}
	runs.Store(0)
	(*h.reg.Load())["hang"].beforeCall = func(*extism.Plugin) { runs.Add(1) }
	if _, err := call(h, "hang", "filter_jsonld_enrich", ""); err == nil {
		t.Fatal("a hang passed")
	}
	if runs.Load() != 1 {
		t.Fatalf("a timed-out filter ran %d times, want 1", runs.Load())
	}
}

func TestCuredTrapDoesNotChargeBreaker(t *testing.T) {
	h := newHost(t)
	load(t, h, "flaky", sdk.Limits{HookTimeoutsMS: timeouts(2000, "filter_trap_on_reuse")})
	for i := range breakerThreshold + 4 {
		if out, err := call(h, "flaky", "filter_trap_on_reuse", ""); err != nil || out != "ok" {
			t.Fatalf("call %d: %q %v; every trap is cured by the retry, so the breaker must stay closed", i+1, out, err)
		}
	}
}
