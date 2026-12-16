package pluginhost

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"hatamoto.dev/core/internal/pluginevents"
)

// EventPublisher stores an emitted event for its subscribers; it reports false
// when the same (emitter, key) was stored before. *pluginevents.Service
// satisfies it.
type EventPublisher interface {
	Publish(ctx context.Context, e pluginevents.Emitted) (bool, error)
}

// maxEmitsPerCall bounds the events one hook call may emit.
const maxEmitsPerCall = 16

// publishTimeout bounds the publish of one call's buffered events.
const publishTimeout = 10 * time.Second

type (
	emitBufKey  struct{}
	eventHopKey struct{}
)

// emitBuffer holds the events a hook call emitted until the call returns.
type emitBuffer struct {
	mu    sync.Mutex
	items []pluginevents.Emitted
	keys  map[string]bool
}

// add queues e. It reports stored=false for a key already queued in this call
// and ok=false when the call has reached maxEmitsPerCall.
func (b *emitBuffer) add(e pluginevents.Emitted) (stored, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e.Key != "" && b.keys[e.Key] {
		return false, true
	}
	if len(b.items) >= maxEmitsPerCall {
		return false, false
	}
	if e.Key != "" {
		if b.keys == nil {
			b.keys = map[string]bool{}
		}
		b.keys[e.Key] = true
	}
	b.items = append(b.items, e)
	return true, true
}

// withEventHop marks ctx as running inside the delivery of an event that is
// hop links away from the first emit; an emit from there carries that hop.
func withEventHop(ctx context.Context, hop int) context.Context {
	return context.WithValue(ctx, eventHopKey{}, hop)
}

func eventHop(ctx context.Context) int {
	h, _ := ctx.Value(eventHopKey{}).(int)
	return h
}

// call runs a guest export for a hook. Events the guest emits during the call
// are buffered and published only when the call returns without an error, so a
// failing hook leaves no events behind. A publish error is logged and never
// turns the hook into a failure.
func (r *Runtime) call(ctx context.Context, plugin, export string, in []byte) ([]byte, error) {
	buf := &emitBuffer{}
	out, err := r.host.Call(context.WithValue(ctx, emitBufKey{}, buf), plugin, export, in)
	if err == nil {
		r.flushEmits(ctx, plugin, buf)
	}
	return out, err
}

func (r *Runtime) flushEmits(ctx context.Context, plugin string, buf *emitBuffer) {
	buf.mu.Lock()
	items := buf.items
	buf.mu.Unlock()
	if len(items) == 0 || r.caps.api == nil || r.caps.api.svc.Events == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
	defer cancel()
	for _, e := range items {
		if _, err := r.caps.api.svc.Events.Publish(ctx, e); err != nil {
			r.log.Warn("plugin event not stored", slog.String("plugin", plugin), slog.String("event", e.Name), slog.Any("error", err))
		}
	}
}
