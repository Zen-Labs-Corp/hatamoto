package guest

import (
	"testing"

	"hatamoto.dev/sdk"
)

func TestOnEvent(t *testing.T) {
	var got sdk.EventDelivery
	OnEvent("emitter.ping", func(d sdk.EventDelivery) error { got = d; return nil })
	h := handlers["on_event_emitter_ping"]
	if h == nil {
		t.Fatal("no handler registered for on_event_emitter_ping")
	}
	if _, err := h([]byte(`{"id":"1","name":"emitter.ping","emitter":"emitter","attempt":2,"payload":{"a":1}}`)); err != nil {
		t.Fatal(err)
	}
	if got.ID != "1" || got.Attempt != 2 || string(got.Payload) != `{"a":1}` {
		t.Errorf("delivery = %+v", got)
	}
}

func TestEmitEventVia(t *testing.T) {
	f := &fakeRunHost{results: map[string]string{sdk.FnEventsEmit: `{"stored":true}`}}
	stored, err := EmitEventVia(f.caller(), "emitter.ping", map[string]int{"a": 1}, "k1")
	if err != nil || !stored {
		t.Fatalf("EmitEventVia = %v, %v", stored, err)
	}
	f.sent(t, sdk.FnEventsEmit, `{"name":"emitter.ping","payload":{"a":1},"key":"k1"}`)
}
