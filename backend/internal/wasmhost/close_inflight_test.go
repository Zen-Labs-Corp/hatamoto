package wasmhost

import (
	"context"
	"errors"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// Unload does not wait out a long hook timeout: a call still running after
// closeGrace is cancelled.
func TestUnloadCancelsInFlightCall(t *testing.T) {
	defer func(g time.Duration) { closeGrace = g }(closeGrace)
	closeGrace = 300 * time.Millisecond
	h := newHost(t)
	load(t, h, "slow", sdk.Limits{HookTimeoutsMS: timeouts(10000, "hostile_loop")})

	done := make(chan error, 1)
	go func() {
		_, err := call(h, "slow", "hostile_loop", "")
		done <- err
	}()
	time.Sleep(300 * time.Millisecond) // the guest is spinning

	start := time.Now()
	if !h.Unload(context.Background(), "slow") {
		t.Fatal("unload reported not loaded")
	}
	if d := time.Since(start); d > 3*time.Second || d < 100*time.Millisecond {
		t.Fatalf("Unload took %s with a 10 s call in flight", d)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the in-flight call succeeded")
		}
		if errors.Is(err, ErrCircuitOpen) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the in-flight call did not return")
	}
}
