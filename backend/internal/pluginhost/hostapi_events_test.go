package pluginhost

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/pluginevents"
	"hatamoto.dev/core/internal/pluginhost/plugintest"
	"hatamoto.dev/sdk"
)

type fakeEvents struct {
	mu   sync.Mutex
	got  []pluginevents.Emitted
	seen map[string]bool
}

func (f *fakeEvents) Publish(_ context.Context, e pluginevents.Emitted) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if e.Key != "" {
		if f.seen == nil {
			f.seen = map[string]bool{}
		}
		if f.seen[e.Emitter+"/"+e.Name+"/"+e.Key] {
			return false, nil
		}
		f.seen[e.Emitter+"/"+e.Name+"/"+e.Key] = true
	}
	f.got = append(f.got, e)
	return true, nil
}

func (f *fakeEvents) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.got)
}

const emitterSchema = `{"type":"object","required":["id"],"properties":{
  "id":{"type":"string","maxLength":8},"email":{"type":"string","x-personal":true}}}`

// newEventsRig is a capa rig whose manifest declares the event capa.done and
// whose host functions publish into a fake.
func newEventsRig(t *testing.T) (*capaRig, *fakeEvents) {
	t.Helper()
	r := newCapaRig(t)
	ev := &fakeEvents{}
	r.rt.Configure(Config{Services: Services{Events: ev}})
	st := r.rt.Load(context.Background(), capaManifest(func(m *sdk.Manifest) {
		m.SDK = "^0.35"
		m.Emits = []sdk.EventDecl{{Name: "capa.done", Schema: jsontext.Value(emitterSchema)}}
	}), plugintest.Build(t, "capa"))
	if !st.Loaded {
		t.Fatalf("capa not loaded: %s", st.Error)
	}
	return r, ev
}

func emitRequest(t *testing.T, args sdk.EventEmitArgs) []byte {
	t.Helper()
	raw, err := jsonx.MarshalPinned(args)
	if err != nil {
		t.Fatal(err)
	}
	in, _ := jsonx.MarshalPinned(sdk.CallRequest{Fn: sdk.FnEventsEmit, Args: raw})
	return in
}

func okEmit(key string) sdk.EventEmitArgs {
	return sdk.EventEmitArgs{Name: "capa.done", Payload: jsontext.Value(`{"id":"a1"}`), Key: key}
}

func TestEventsEmitRefusals(t *testing.T) {
	r, ev := newEventsRig(t)
	for name, args := range map[string]any{
		"undeclared name":   sdk.EventEmitArgs{Name: "capa.other", Payload: jsontext.Value(`{"id":"a"}`)},
		"foreign name":      sdk.EventEmitArgs{Name: "other.done", Payload: jsontext.Value(`{"id":"a"}`)},
		"schema: missing":   sdk.EventEmitArgs{Name: "capa.done", Payload: jsontext.Value(`{}`)},
		"schema: too long":  sdk.EventEmitArgs{Name: "capa.done", Payload: jsontext.Value(`{"id":"123456789"}`)},
		"payload too big":   sdk.EventEmitArgs{Name: "capa.done", Payload: jsontext.Value(`{"id":"a","pad":"` + strings.Repeat("x", sdk.MaxEventPayloadBytes) + `"}`)},
		"NUL in a string":   sdk.EventEmitArgs{Name: "capa.done", Payload: jsontext.Value(`{"id":"a\u0000b"}`)},
		"NUL in a name":     sdk.EventEmitArgs{Name: "capa.done", Payload: jsontext.Value(`{"id":"a","x\u0000":1}`)},
		"NUL in the key":    okEmit("k\x00"),
		"no payload":        sdk.EventEmitArgs{Name: "capa.done"},
		"key too long":      okEmit(strings.Repeat("k", sdk.MaxEventKeyBytes+1)),
		"unknown arg field": map[string]any{"name": "capa.done", "payload": map[string]any{"id": "a"}, "extra": 1},
	} {
		o := r.do(t, sdk.FnEventsEmit, args)
		if o.Code != sdk.ErrInvalidArgument {
			t.Errorf("%s: %+v, want invalid_argument", name, o)
		}
		if strings.Contains(o.Msg, "file:") {
			t.Errorf("%s: message leaks a path: %q", name, o.Msg)
		}
	}
	if ev.count() != 0 {
		t.Fatalf("a refused emit reached the publisher: %d", ev.count())
	}
	// An escaped backslash before u0000 is plain text, not a NUL.
	if o := r.do(t, sdk.FnEventsEmit, sdk.EventEmitArgs{Name: "capa.done", Payload: jsontext.Value(`{"id":"a\\u0000"}`)}); o.Code != "" {
		t.Errorf("escaped backslash: %+v", o)
	}
	// A key of exactly the limit is fine.
	if o := r.do(t, sdk.FnEventsEmit, okEmit(strings.Repeat("k", sdk.MaxEventKeyBytes))); o.Code != "" {
		t.Errorf("key at the limit: %+v", o)
	}
}

func TestEventsEmitUnavailableWithoutPublisher(t *testing.T) {
	r := newCapaRig(t)
	st := r.rt.Load(context.Background(), capaManifest(func(m *sdk.Manifest) {
		m.SDK = "^0.35"
		m.Emits = []sdk.EventDecl{{Name: "capa.done", Schema: jsontext.Value(emitterSchema)}}
	}), plugintest.Build(t, "capa"))
	if !st.Loaded {
		t.Fatal(st.Error)
	}
	if o := r.do(t, sdk.FnEventsEmit, okEmit("")); o.Code != sdk.ErrUnavailable {
		t.Fatalf("%+v, want unavailable", o)
	}
}

func TestEventsEmitHopLimit(t *testing.T) {
	r, ev := newEventsRig(t)
	if o := r.doCtx(t, withEventHop(context.Background(), sdk.MaxEventHops-1), sdk.FnEventsEmit, okEmit("")); o.Code != "" {
		t.Fatalf("below the limit: %+v", o)
	}
	if got := ev.got[0].Hop; got != sdk.MaxEventHops-1 {
		t.Errorf("hop = %d, want %d", got, sdk.MaxEventHops-1)
	}
	if o := r.doCtx(t, withEventHop(context.Background(), sdk.MaxEventHops), sdk.FnEventsEmit, okEmit("")); o.Code != sdk.ErrInvalidArgument {
		t.Fatalf("at the limit: %+v, want invalid_argument", o)
	}
}

// Events emitted inside a hook call reach the publisher only after the call
// returned without an error.
func TestEventsEmitPublishedOnlyWhenTheCallSucceeds(t *testing.T) {
	r, ev := newEventsRig(t)
	ctx := context.Background()
	in := emitRequest(t, okEmit("k1"))

	if _, err := r.rt.call(ctx, "capa", "call_host_fail", in); err == nil {
		t.Fatal("call_host_fail must fail")
	}
	if n := ev.count(); n != 0 {
		t.Fatalf("an emit inside a failing call was published (%d): ctx values did not stop it", n)
	}

	if _, err := r.rt.call(ctx, "capa", "call_host", in); err != nil {
		t.Fatal(err)
	}
	if n := ev.count(); n != 1 {
		t.Fatalf("published %d events after a successful call, want 1", n)
	}
	e := ev.got[0]
	if e.Emitter != "capa" || e.Name != "capa.done" || e.Key != "k1" || e.Hop != 0 {
		t.Errorf("event = %+v", e)
	}
}

func TestEventsEmitBufferLimitsAndDedupes(t *testing.T) {
	r, ev := newEventsRig(t)
	var buf emitBuffer
	ctx := context.WithValue(context.Background(), emitBufKey{}, &buf)

	dup := func() outcome { return r.doCtx(t, ctx, sdk.FnEventsEmit, okEmit("same")) }
	var res sdk.EventEmitResult
	for i, want := range []bool{true, false} {
		o := dup()
		if o.Code != "" {
			t.Fatalf("emit %d: %+v", i, o)
		}
		if err := jsonx.UnmarshalPinned(o.Result, &res); err != nil || res.Stored != want {
			t.Fatalf("emit %d: stored = %v (%v), want %v", i, res.Stored, err, want)
		}
	}
	for i := 1; i < maxEmitsPerCall; i++ {
		if o := r.doCtx(t, ctx, sdk.FnEventsEmit, okEmit("")); o.Code != "" {
			t.Fatalf("emit %d: %+v", i, o)
		}
	}
	if o := r.doCtx(t, ctx, sdk.FnEventsEmit, okEmit("")); o.Code != sdk.ErrRateLimited {
		t.Fatalf("emit over the cap: %+v, want rate_limited", o)
	}
	if ev.count() != 0 {
		t.Errorf("buffered emits were published early: %d", ev.count())
	}
	if len(buf.items) != maxEmitsPerCall {
		t.Errorf("buffer holds %d, want %d", len(buf.items), maxEmitsPerCall)
	}
}

func TestEventsEmitCarriesPublicPayload(t *testing.T) {
	r, ev := newEventsRig(t)
	args := sdk.EventEmitArgs{Name: "capa.done", Payload: jsontext.Value(`{"id":"a1","email":"x@example.com"}`)}
	if o := r.do(t, sdk.FnEventsEmit, args); o.Code != "" {
		t.Fatal(o)
	}
	e := ev.got[0]
	if string(e.Public) != `{"id":"a1"}` || !strings.Contains(string(e.Payload), "email") {
		t.Errorf("payload %s public %s", e.Payload, e.Public)
	}
	// Nothing personal: no separate public copy.
	if o := r.do(t, sdk.FnEventsEmit, okEmit("")); o.Code != "" {
		t.Fatal(o)
	}
	if ev.got[1].Public != nil {
		t.Errorf("public = %s, want nil when nothing is personal", ev.got[1].Public)
	}
}

func TestEventsEmitDeniedInRuns(t *testing.T) {
	r, ev := newEventsRig(t)
	for _, phase := range []string{sdk.RunPhaseFetch, sdk.RunPhaseTransform} {
		ctx := WithRun(context.Background(), RunCtx{Plugin: "capa", Name: "import", Phase: phase})
		if o := r.doCtx(t, ctx, sdk.FnEventsEmit, okEmit("")); o.Code != sdk.ErrPhaseDenied {
			t.Errorf("%s: %+v, want phase_denied", phase, o)
		}
	}
	if ev.count() != 0 {
		t.Fatal("an emit inside a run was published")
	}
}

// stored means "accepted for this call": a key the publisher already holds from
// an earlier call is still accepted, and dropped silently after the call.
func TestEventsEmitStoredMeansAcceptedForThisCall(t *testing.T) {
	r, ev := newEventsRig(t)
	ev.seen = map[string]bool{"capa/capa.done/old": true}
	var buf emitBuffer
	ctx := context.WithValue(context.Background(), emitBufKey{}, &buf)
	o := r.doCtx(t, ctx, sdk.FnEventsEmit, okEmit("old"))
	var res sdk.EventEmitResult
	if o.Code != "" || jsonx.UnmarshalPinned(o.Result, &res) != nil || !res.Stored {
		t.Fatalf("key stored earlier: %+v stored=%v, want accepted", o, res.Stored)
	}
	if len(buf.items) != 1 {
		t.Errorf("buffer holds %d, want 1", len(buf.items))
	}
}

// The dedupe key is the event name and the key together.
func TestEmitBufferDedupesPerName(t *testing.T) {
	var b emitBuffer
	ev := func(name, key string) pluginevents.Emitted {
		return pluginevents.Emitted{Emitter: "capa", Name: name, Key: key}
	}
	for _, c := range []struct {
		name, key string
		want      bool
	}{{"capa.a", "k", true}, {"capa.b", "k", true}, {"capa.a", "k", false}, {"capa.b", "k", false}} {
		if got, ok := b.add(ev(c.name, c.key)); !ok || got != c.want {
			t.Errorf("add(%s, %s) = %v, want %v", c.name, c.key, got, c.want)
		}
	}
}

// DeliverEvent skips a subscriber whose current manifest does not list the event.
func TestDeliverEventSkipsPluginThatDoesNotSubscribe(t *testing.T) {
	r, _ := newEventsRig(t)
	err := r.rt.DeliverEvent(context.Background(), pluginevents.Delivery{Emitter: "capa", Subscriber: "capa", Name: "capa.done"})
	if !errors.Is(err, pluginevents.ErrSkip) {
		t.Fatalf("DeliverEvent = %v, want ErrSkip", err)
	}
}
