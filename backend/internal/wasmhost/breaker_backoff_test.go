package wasmhost

import (
	"errors"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// Waiting for a free instance is never charged to the hook deadline: calls
// that queue longer than their timeout still succeed and leave the breaker closed.
func TestQueueWaitIsNotChargedToFilterDeadline(t *testing.T) {
	h := newHost(t)
	const export = "filter_render_head"
	load(t, h, "good", sdk.Limits{MaxInstances: 1, HookTimeoutsMS: timeouts(250, export)})
	if _, err := call(h, "good", export, ""); err != nil {
		t.Fatalf("warm call: %v", err)
	}
	p := (*h.reg.Load())["good"]
	p.slots <- struct{}{} // hold the only slot, longer than the hook timeout

	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := call(h, "good", export, "")
			errs <- err
		}()
	}
	time.Sleep(400 * time.Millisecond) // > 250 ms timeout, < minSlotWait
	<-p.slots
	wg.Wait()
	close(errs)
	for err := range errs {
		if errors.Is(err, ErrCircuitOpen) {
			t.Fatalf("queued call hit an open breaker: %v", err)
		}
		if err != nil && !errors.Is(err, ErrSaturated) {
			t.Fatalf("queued call failed: %v", err)
		}
	}
	// Before the final call: succeeded() clears the entry, so checking after it proves nothing.
	p.brkMu.Lock()
	b := p.breakers[export]
	p.brkMu.Unlock()
	if b != nil {
		t.Fatalf("breaker has an entry after queued calls: %+v", *b)
	}
	if _, err := call(h, "good", export, ""); err != nil {
		t.Fatalf("call after the queue drained: %v", err)
	}
}

func failN(p *plugin, export string, n int) {
	for range n {
		p.failed(export, p.now())
	}
}

// checkPause asserts export "x" is open for exactly want: still refused 1 ms
// before it ends, allowed at the end.
func checkPause(t *testing.T, p *plugin, c *fakeClock, want time.Duration) {
	t.Helper()
	if p.allow("x") {
		t.Fatal("breaker not open")
	}
	c.Advance(want - time.Millisecond)
	if p.allow("x") {
		t.Fatalf("allowed 1ms before the %v pause ended", want)
	}
	c.Advance(time.Millisecond)
	if !p.allow("x") {
		t.Fatalf("still open after the %v pause", want)
	}
}

func TestBreakerBacksOff(t *testing.T) {
	h, c := clockedHost(t)
	load(t, h, "bad", sdk.Limits{})
	p := (*h.reg.Load())["bad"]

	failN(p, "x", breakerThreshold)
	checkPause(t, p, c, breakerFirstCooldown)
	for _, want := range []time.Duration{10 * time.Second, 20 * time.Second, breakerCooldown, breakerCooldown} {
		p.failed("x", p.now()) // the probe after the pause fails: re-open at once
		checkPause(t, p, c, want)
	}

	p.succeeded("x")
	failN(p, "x", breakerThreshold-1)
	if !p.allow("x") {
		t.Fatal("opened below the threshold")
	}
	p.failed("x", p.now())
	checkPause(t, p, c, breakerFirstCooldown)
}

func TestBreakerInFlightFailuresDoNotEscalate(t *testing.T) {
	h, c := clockedHost(t)
	load(t, h, "bad", sdk.Limits{})
	p := (*h.reg.Load())["bad"]

	failN(p, "x", breakerThreshold)
	failN(p, "x", 2) // calls that were already running when it opened
	checkPause(t, p, c, breakerFirstCooldown)
}

// A call admitted before the breaker opened can fail after the pause; that
// says nothing about the guest now, so it must not re-open or escalate.
func TestBreakerStaleAdmissionDoesNotReopen(t *testing.T) {
	h, c := clockedHost(t)
	load(t, h, "bad", sdk.Limits{})
	p := (*h.reg.Load())["bad"]

	stale := p.now() // admitted while the breaker was still closed
	failN(p, "x", breakerThreshold)
	c.Advance(breakerFirstCooldown) // the pause is over
	p.failed("x", stale)
	if !p.allow("x") {
		t.Fatal("a call admitted before the pause re-opened the breaker")
	}
	p.failed("x", p.now()) // a real probe still re-opens, one step up
	checkPause(t, p, c, 10*time.Second)
}

func TestBreakerReopensAfterCooldownEndToEnd(t *testing.T) {
	h, c := clockedHost(t)
	load(t, h, "bad", sdk.Limits{MemoryPages: 256, HookTimeoutsMS: timeouts(300, "hostile_panic")})
	for range breakerThreshold {
		if _, err := call(h, "bad", "hostile_panic", ""); err == nil || errors.Is(err, ErrCircuitOpen) {
			t.Fatalf("want a trap while closed, got %v", err)
		}
	}
	if _, err := call(h, "bad", "hostile_panic", ""); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("want ErrCircuitOpen, got %v", err)
	}
	c.Advance(breakerFirstCooldown)
	if _, err := call(h, "bad", "hostile_panic", ""); err == nil || errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("probe after the pause should run the guest and trap, got %v", err)
	}
	if _, err := call(h, "bad", "hostile_panic", ""); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("want ErrCircuitOpen again, got %v", err)
	}
}
