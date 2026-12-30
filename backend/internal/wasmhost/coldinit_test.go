package wasmhost

import (
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// The host runs a guest's runtime start inside the first call of a new
// instance. Under a burst every cold instance does that on a busy host, so the
// start must not be charged to the hook's own deadline: a guest whose start
// takes longer than its timeout still answers its first call, and a warm
// instance keeps the plain deadline.
func TestColdInstanceStartDoesNotEatTheDeadline(t *testing.T) {
	h := newHost(t)
	m := hookManifest("heavy", sdk.Limits{HookTimeoutsMS: timeouts(80, "echo", "hostile_loop")}, map[string]string{"init_ms": "200"})
	if err := h.load(t.Context(), m, hostileWasm); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	out, err := call(h, "heavy", "echo", "first")
	if err != nil || out != "first" {
		t.Fatalf("first call on a cold instance after %s: %q %v, want an answer (its start is not the hook's time)", time.Since(start), out, err)
	}
	if out, err := call(h, "heavy", "echo", "second"); err != nil || out != "second" {
		t.Fatalf("warm call: %q %v", out, err)
	}

	// A hang is still cut near its own timeout once the instance is warm...
	start = time.Now()
	if _, err := call(h, "heavy", "hostile_loop", ""); err == nil {
		t.Fatal("hang was not cut")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("hang ran %s", d)
	}
}
