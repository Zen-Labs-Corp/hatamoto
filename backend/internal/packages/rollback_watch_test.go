package packages

import (
	"testing"
	"time"
)

// watchRig is a manager with no database whose automatic rollback is a channel.
type watchRig struct {
	m     *Manager
	fired chan watchEntry
	at    time.Time
}

func newWatchRig(t *testing.T) *watchRig {
	t.Helper()
	r := &watchRig{fired: make(chan watchEntry, 4), at: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)}
	r.m = &Manager{now: func() time.Time { return r.at }}
	r.m.fireHookRollback = func(plugin string, e watchEntry) {
		// Like the real one, it waits for the manager lock.
		r.m.mu.Lock()
		defer r.m.mu.Unlock()
		r.fired <- e
	}
	return r
}

func (r *watchRig) fail(n int) {
	for range n {
		r.m.PluginCallFailed("forms")
	}
}

func (r *watchRig) expectFired(t *testing.T) watchEntry {
	t.Helper()
	select {
	case e := <-r.fired:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no automatic rollback started")
		return watchEntry{}
	}
}

func (r *watchRig) expectQuiet(t *testing.T) {
	t.Helper()
	select {
	case e := <-r.fired:
		t.Fatalf("unexpected automatic rollback: %+v", e)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestWatchFewerThanLimitDoesNotFire(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.fail(AutoRollbackFailures - 1)
	r.expectQuiet(t)
}

func TestWatchFiresOnceAtLimit(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.fail(AutoRollbackFailures + 1)
	e := r.expectFired(t)
	if e.sha != "new" || e.prevSHA != "old" || e.fails != AutoRollbackFailures {
		t.Fatalf("fired with %+v", e)
	}
	r.expectQuiet(t)
}

func TestWatchIgnoresFailuresAfterTheWindow(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.at = r.at.Add(AutoRollbackWindow + time.Second)
	r.fail(AutoRollbackFailures * 2)
	r.expectQuiet(t)
}

func TestWatchCountsFailuresInsideTheWindow(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.fail(AutoRollbackFailures - 1)
	r.at = r.at.Add(AutoRollbackWindow - time.Second)
	r.fail(1)
	r.expectFired(t)
}

func TestWatchIgnoresUnknownPlugin(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("other", "new", "old", r.at)
	r.fail(AutoRollbackFailures)
	r.expectQuiet(t)
}

func TestWatchDisarmStopsCounting(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.fail(AutoRollbackFailures - 1)
	r.m.disarm("forms")
	r.fail(AutoRollbackFailures)
	r.expectQuiet(t)
}

func TestWatchNeverBlocksOnTheManagerLock(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.m.mu.Lock()
	done := make(chan struct{})
	go func() {
		r.fail(AutoRollbackFailures)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("PluginCallFailed waited for the manager lock")
	}
	r.expectQuiet(t) // the rollback waits for the lock the test holds
	r.m.mu.Unlock()
	r.expectFired(t)
}

func TestWatchSuccessResetsTheFailureCount(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	for range 3 {
		r.fail(AutoRollbackFailures - 1)
		r.m.PluginCallSucceeded("forms")
	}
	r.expectQuiet(t)
	r.fail(AutoRollbackFailures)
	r.expectFired(t)
}

func TestWatchSuccessOfAnotherPluginDoesNotReset(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.fail(AutoRollbackFailures - 1)
	r.m.PluginCallSucceeded("other")
	r.fail(1)
	r.expectFired(t)
}
