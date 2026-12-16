package pluginhost

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginevents"
	"hatamoto.dev/sdk"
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

// add queues e. It reports stored=false for a name and key already queued in this call
// and ok=false when the call has reached maxEmitsPerCall.
func (b *emitBuffer) add(e pluginevents.Emitted) (stored, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	dedupe := e.Name + "\x00" + e.Key
	if e.Key != "" && b.keys[dedupe] {
		return false, true
	}
	if len(b.items) >= maxEmitsPerCall {
		return false, false
	}
	if e.Key != "" {
		if b.keys == nil {
			b.keys = map[string]bool{}
		}
		b.keys[dedupe] = true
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

// SubscribersOf lists, sorted, the loaded plugins that subscribe to event and
// export its handler, provided the emitting plugin is loaded too.
func (r *Runtime) SubscribersOf(event string) []string {
	emitter, _, ok := sdk.ValidEventName(event)
	if !ok {
		return nil
	}
	var subs []string
	emitterLoaded := false
	for _, st := range r.Statuses() {
		if !st.Loaded {
			continue
		}
		if st.Name == emitter {
			emitterLoaded = true
		}
		if slices.Contains(st.Manifest.Subscribes, event) && r.host.HasExport(st.Name, sdk.EventExport(event)) {
			subs = append(subs, st.Name)
		}
	}
	if !emitterLoaded {
		return nil
	}
	slices.Sort(subs)
	return subs
}

// DeliverEvent calls the subscriber's handler for d. It returns
// pluginevents.ErrSkip when the emitter or the subscriber is not loaded, or
// when the subscriber's current manifest no longer lists the event in
// Subscribes or the plugin lacks the handler export. A
// subscriber without events.personal gets the payload without its personal
// properties.
func (r *Runtime) DeliverEvent(ctx context.Context, d pluginevents.Delivery) error {
	if st, ok := r.status(d.Emitter); !ok || !st.Loaded {
		return pluginevents.ErrSkip
	}
	st, ok := r.status(d.Subscriber)
	if !ok || !st.Loaded || !slices.Contains(st.Manifest.Subscribes, d.Name) ||
		!r.host.HasExport(d.Subscriber, sdk.EventExport(d.Name)) {
		return pluginevents.ErrSkip
	}
	payload := d.Payload
	if d.Public != nil && !r.caps.grants.Has(d.Subscriber, sdk.PermEventsPersonal) {
		payload = d.Public
	}
	in, err := jsonx.MarshalPinned(sdk.EventDelivery{
		ID: d.ID, Name: d.Name, Emitter: d.Emitter, Key: d.Key,
		EmittedAt: d.EmittedAt.UTC().Format(time.RFC3339), Attempt: d.Attempts + 1,
		Payload: jsontext.Value(payload),
	})
	if err != nil {
		return err
	}
	if _, err := r.call(withEventHop(ctx, d.Hop+1), d.Subscriber, sdk.EventExport(d.Name), in); err != nil {
		return fmt.Errorf("deliver %s to %s: %w", d.Name, d.Subscriber, err)
	}
	return nil
}
