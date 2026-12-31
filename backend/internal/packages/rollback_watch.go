package packages

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"hatamoto.dev/core/internal/pluginhost"
)

// AutoRollbackFailures failed plugin calls in a row, with no successful call
// since the update, within AutoRollbackWindow of it roll the update back:
// "fails its first calls". A successful call resets the count, so a few
// failing requests among working ones never roll an update back.
const AutoRollbackFailures = 5

// AutoRollbackWindow is how long after an update its failures are watched.
const AutoRollbackWindow = 10 * time.Minute

// hookRollbackTimeout bounds the automatic rollback a run of failed calls starts.
const hookRollbackTimeout = 2 * time.Minute

// watchEntry is the watch on one updated plugin.
type watchEntry struct {
	// sha is the version being watched, prevSHA the one it replaced.
	sha, prevSHA string
	until        time.Time
	fails        int
	fired        bool
}

// updateWatch holds the watch entries. It has its own lock so a failed call
// never waits for the manager lock.
type updateWatch struct {
	mu sync.Mutex
	m  map[string]*watchEntry
	// n is len(m), readable without the lock so successful calls of plugins
	// that are not watched cost one atomic load.
	n atomic.Int32
}

// AutoRollback says an update was rolled back on its own, or why it could not be.
type AutoRollback struct {
	Name string
	// FromVersion is the version that failed, ToVersion the one put back.
	FromVersion, ToVersion string
	// Reason is the failure, for example "failed to load: ...".
	Reason string
	// Refused is "" or why the plugin could not be rolled back and stays as it is.
	Refused string
}

// clock is the manager's time source.
func (m *Manager) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

// arm starts watching plugin name at version sha, which replaced prevSHA at since.
func (m *Manager) arm(name, sha, prevSHA string, since time.Time) {
	m.watch.mu.Lock()
	defer m.watch.mu.Unlock()
	if m.watch.m == nil {
		m.watch.m = map[string]*watchEntry{}
	}
	m.watch.m[name] = &watchEntry{sha: sha, prevSHA: prevSHA, until: since.Add(AutoRollbackWindow)}
	m.watch.n.Store(int32(len(m.watch.m)))
}

// disarm stops watching plugin name.
func (m *Manager) disarm(name string) {
	m.watch.mu.Lock()
	defer m.watch.mu.Unlock()
	delete(m.watch.m, name)
	m.watch.n.Store(int32(len(m.watch.m)))
}

// PluginCallSucceeded tells the watch of plugin that a call worked: the
// failures so far were not "failing from the start", so the count starts again.
// An entry past its window is dropped. It never waits for the manager lock.
func (m *Manager) PluginCallSucceeded(plugin string) {
	if m.watch.n.Load() == 0 {
		return
	}
	m.watch.mu.Lock()
	defer m.watch.mu.Unlock()
	e, ok := m.watch.m[plugin]
	if !ok {
		return
	}
	if m.clock().After(e.until) {
		delete(m.watch.m, plugin)
		m.watch.n.Store(int32(len(m.watch.m)))
		return
	}
	if !e.fired {
		e.fails = 0
	}
}

// watched returns a copy of the entry of name.
func (m *Manager) watched(name string) (watchEntry, bool) {
	m.watch.mu.Lock()
	defer m.watch.mu.Unlock()
	e, ok := m.watch.m[name]
	if !ok {
		return watchEntry{}, false
	}
	return *e, true
}

// PluginCallFailed counts a failed call of plugin (wasmhost.AddErrorObserver
// feeds it). It is cheap and never waits for the manager lock: at
// AutoRollbackFailures failures inside the window it starts one automatic
// rollback in the background.
func (m *Manager) PluginCallFailed(plugin string) {
	m.watch.mu.Lock()
	e, ok := m.watch.m[plugin]
	if !ok || e.fired || m.clock().After(e.until) {
		m.watch.mu.Unlock()
		return
	}
	e.fails++
	if e.fails < AutoRollbackFailures {
		m.watch.mu.Unlock()
		return
	}
	e.fired = true
	snap := *e
	m.watch.mu.Unlock()
	fire := m.fireHookRollback
	if fire == nil {
		fire = m.hookFailureRollback
	}
	go fire(plugin, snap)
}

// hookFailureRollback rolls plugin back after repeated failed calls, unless
// the live version is no longer the watched one.
func (m *Manager) hookFailureRollback(plugin string, e watchEntry) {
	ctx, cancel := context.WithTimeout(context.Background(), hookRollbackTimeout)
	defer cancel()
	m.mu.Lock()
	defer m.mu.Unlock()
	live, err := m.store.Get(ctx, KindPlugin, plugin)
	if err != nil || live.SHA256 != e.sha {
		return
	}
	m.disarm(plugin)
	m.autoRollbackLocked(ctx, plugin, e.prevSHA, fmt.Sprintf("failed %d calls after the update", e.fails))
}

// loadFailure says why a plugin the last reconcile loaded did not come up, or "" when it did.
func (m *Manager) loadFailure(name string) string {
	if l, ok := m.loaded[name]; ok && l.err != "" {
		return "was refused: " + l.err
	}
	if m.Plugins == nil {
		return ""
	}
	for _, st := range m.Plugins.Statuses() {
		if st.Name != name {
			continue
		}
		switch {
		case st.Error != "":
			return "failed to load: " + st.Error
		case !st.Loaded:
			return "failed to load"
		case pluginhost.IsMigrationFailure(st.DataError):
			return "failed to migrate its data: " + st.DataError
		}
	}
	return ""
}

// armPending arms the watch for each plugin in newly that has no entry and
// whose update snapshot is recent: an update made by the CLI, another
// replica, or before a restart.
func (m *Manager) armPending(ctx context.Context, newly []string) {
	now := m.clock()
	for _, name := range newly {
		if _, ok := m.watched(name); ok {
			continue
		}
		snap, pending, err := m.store.PendingUpdate(ctx, name, m.loaded[name].sha, now.Add(-AutoRollbackWindow))
		if err != nil {
			m.Logger.Error("packages: read pending update", "plugin", name, "error", err)
			continue
		}
		if pending {
			m.arm(name, snap.NextSHA256, snap.SHA256, snap.CreatedAt)
		}
	}
}

// checkLoadFailures rolls back each watched plugin in newly that did not load
// its new version. It is called at the end of reconcile with m.mu held.
func (m *Manager) checkLoadFailures(ctx context.Context, newly []string) {
	for _, name := range newly {
		e, ok := m.watched(name)
		if !ok || e.sha != m.loaded[name].sha {
			continue
		}
		why := m.loadFailure(name)
		if why == "" {
			continue
		}
		// Disarm first: the rollback reconciles again.
		m.disarm(name)
		m.autoRollbackLocked(ctx, name, e.prevSHA, why)
	}
}

// autoRollbackLocked puts plugin name back to the version prevSHA after
// reason, and records the outcome for Install and the owner's notice. It runs
// the trust gates that need no index fetch. A refusal leaves the plugin as it
// is. The caller holds m.mu and has disarmed the watch.
func (m *Manager) autoRollbackLocked(ctx context.Context, name, prevSHA, reason string) *AutoRollback {
	live, err := m.store.Get(ctx, KindPlugin, name)
	if err != nil {
		return nil
	}
	out := &AutoRollback{Name: name, FromVersion: live.Version, Reason: reason}
	p, vr, err := m.loadRollbackTarget(ctx, live, prevSHA, true)
	if err == nil {
		out.ToVersion = vr.Version
		err = m.rollbackPluginLocked(ctx, live, p, vr, pluginRollback{allowNoSnapshot: true, auto: true, reason: reason})
	}
	if err != nil {
		var refused *RollbackRefusedError
		switch {
		case errors.As(err, &refused):
			out.Refused = refusalText(refused.Fallback, refused.Err)
		case errors.Is(err, ErrNotFound):
			out.Refused = "the previous version is no longer kept"
		default:
			out.Refused = err.Error()
		}
		m.Logger.Error("packages: automatic rollback not done", "plugin", name, "reason", reason, "error", err)
	} else {
		m.Logger.Warn("packages: plugin rolled back after a failed update", "plugin", name, "from", out.FromVersion, "to", out.ToVersion, "reason", reason)
	}
	if m.autoRolled == nil {
		m.autoRolled = map[string]*AutoRollback{}
	}
	m.autoRolled[name] = out
	return out
}
