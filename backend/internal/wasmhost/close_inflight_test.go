package wasmhost

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// Unload does not wait out a rewrite provider's long backstop: a call still
// running after closeGrace is cancelled.
func TestUnloadCancelsInFlightCall(t *testing.T) {
	defer func(g time.Duration) { closeGrace = g }(closeGrace)
	closeGrace = 300 * time.Millisecond
	h := newHost(t)
	m := manifest("slow", sdk.Limits{HookTimeoutsMS: timeouts(10000, "hostile_loop")})
	m.RewriteProvider = true
	if err := h.load(context.Background(), m, hostileWasm); err != nil {
		t.Fatal(err)
	}

	p := (*h.reg.Load())["slow"]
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
		p.brkMu.Lock()
		defer p.brkMu.Unlock()
		if b := p.breakers["hostile_loop"]; b != nil {
			t.Fatalf("the cancelled call was charged to the breaker: %d failures", b.fails)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the in-flight call did not return")
	}
}

// An ordinary plugin's grace is its call backstop, not closeGrace: a call that
// outlives closeGrace still finishes across an unload.
func TestUnloadLetsOrdinaryPluginCallFinish(t *testing.T) {
	defer func(g time.Duration) { closeGrace = g }(closeGrace)
	closeGrace = 100 * time.Millisecond
	h := newHost(t)
	h.SetHostCall(func(context.Context, string, []byte) []byte {
		time.Sleep(700 * time.Millisecond)
		return []byte("slept")
	})
	load(t, h, "plain", sdk.Limits{})

	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := call(h, "plain", "host_call", "x")
		done <- result{out, err}
	}()
	time.Sleep(200 * time.Millisecond) // inside the host call, past closeGrace

	if !h.Unload(context.Background(), "plain") {
		t.Fatal("unload reported not loaded")
	}
	select {
	case r := <-done:
		if r.err != nil || !strings.Contains(r.out, "slept") {
			t.Fatalf("the in-flight call was cut: %q %v", r.out, r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the in-flight call did not return")
	}
}

func TestCloseGraceFor(t *testing.T) {
	if got := closeGraceFor(sdk.Manifest{RewriteProvider: true}); got != closeGrace {
		t.Errorf("rewrite provider: %s", got)
	}
	if got := closeGraceFor(sdk.Manifest{}); got != 10*time.Second {
		t.Errorf("plain plugin: %s", got)
	}
}

// A guest waiting in a host function that honours the call context (as
// http.fetch does) is released by the cancel: Unload returns within the grace
// although the upstream server is still sleeping.
func TestUnloadCancelsSlowHTTPHostCall(t *testing.T) {
	defer func(g time.Duration) { closeGrace = g }(closeGrace)
	closeGrace = 300 * time.Millisecond
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	h := newHost(t)
	h.SetHostCall(func(ctx context.Context, _ string, _ []byte) []byte {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return []byte("cancelled")
		}
		resp.Body.Close()
		return []byte("done")
	})
	m := manifest("slowhttp", sdk.Limits{HookTimeoutsMS: timeouts(40000, "host_call")})
	m.RewriteProvider = true
	if err := h.load(context.Background(), m, hostileWasm); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = call(h, "slowhttp", "host_call", "x")
	}()
	time.Sleep(200 * time.Millisecond) // the guest waits for the server

	start := time.Now()
	h.Unload(context.Background(), "slowhttp")
	t.Logf("unload took %s", time.Since(start))
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("Unload took %s with a slow HTTP host call in flight", d)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the in-flight call did not return")
	}
}
