package packages

import (
	"testing"
	"time"
)

// watchRig is a manager with no database.
type watchRig struct {
	m  *Manager
	at time.Time
}

func newWatchRig(t *testing.T) *watchRig {
	t.Helper()
	r := &watchRig{at: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)}
	r.m = &Manager{now: func() time.Time { return r.at }}
	return r
}

func (r *watchRig) fail(n int) {
	for range n {
		r.m.PluginCallFailed("forms")
	}
}

func (r *watchRig) wantNoNotice(t *testing.T) {
	t.Helper()
	if f := r.m.FailingPlugins(); len(f) != 0 {
		t.Fatalf("unexpected failing notice: %+v", f)
	}
}

func (r *watchRig) wantNotice(t *testing.T) {
	t.Helper()
	f, ok := r.m.FailingPlugins()["forms"]
	if !ok || f.SHA != "new" || f.PrevSHA != "old" {
		t.Fatalf("failing = %+v", r.m.FailingPlugins())
	}
}

func TestWatchFewerThanLimitNoNotice(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.fail(AutoRollbackFailures - 1)
	r.wantNoNotice(t)
}

func TestWatchNoticeAtLimit(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.fail(AutoRollbackFailures)
	r.wantNotice(t)
}

func TestWatchIgnoresFailuresAfterTheWindow(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.at = r.at.Add(AutoRollbackWindow + time.Second)
	r.fail(AutoRollbackFailures * 2)
	r.wantNoNotice(t)
}

func TestWatchCountsFailuresInsideTheWindow(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.fail(AutoRollbackFailures - 1)
	r.at = r.at.Add(AutoRollbackWindow - time.Second)
	r.fail(1)
	r.wantNotice(t)
}

func TestWatchIgnoresUnknownPlugin(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("other", "new", "old", r.at)
	r.fail(AutoRollbackFailures)
	r.wantNoNotice(t)
}

func TestWatchDisarmStopsCounting(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.fail(AutoRollbackFailures - 1)
	r.m.disarm("forms")
	r.fail(AutoRollbackFailures)
	r.wantNoNotice(t)
}

func TestWatchNeverBlocksOnTheManagerLock(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	done := make(chan struct{})
	go func() {
		r.fail(AutoRollbackFailures)
		_ = r.m.FailingPlugins()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the failure count waited for the manager lock")
	}
}

func TestWatchSuccessResetsTheFailureCount(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	for range 3 {
		r.fail(AutoRollbackFailures - 1)
		r.m.PluginCallSucceeded("forms")
	}
	r.wantNoNotice(t)
	r.fail(AutoRollbackFailures)
	r.wantNotice(t)
}

func TestWatchSuccessOfAnotherPluginDoesNotReset(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.fail(AutoRollbackFailures - 1)
	r.m.PluginCallSucceeded("other")
	r.fail(1)
	r.wantNotice(t)
}

func TestWatchNewUpdateClearsTheNotice(t *testing.T) {
	r := newWatchRig(t)
	r.m.arm("forms", "new", "old", r.at)
	r.fail(AutoRollbackFailures)
	r.m.arm("forms", "newer", "new", r.at)
	r.wantNoNotice(t)
}
