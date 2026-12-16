package sdk

import (
	jsonv2 "encoding/json/v2"
	"testing"
)

// TestContractPluginEvents pins the plugin events manifest surface (SDK 0.35).
func TestContractPluginEvents(t *testing.T) {
	if MaxEmits != 16 || MaxSubscribes != 16 || MaxEventSchemaBytes != 8<<10 ||
		MaxEventPayloadBytes != 32<<10 || MaxEventKeyBytes != 120 || MaxEventHops != 4 {
		t.Error("an event limit changed")
	}
	if EventSegmentPattern != `^[a-z][a-z0-9_]{0,39}$` {
		t.Errorf("EventSegmentPattern = %q", EventSegmentPattern)
	}
	if got := EventExport("a-b.c_d"); got != "on_event_a_b_c_d" {
		t.Errorf("EventExport = %q", got)
	}
	if PermEventsPersonal != "events.personal" || !ValidGrant(PermEventsPersonal) {
		t.Errorf("PermEventsPersonal = %q", PermEventsPersonal)
	}
	d, err := jsonv2.Marshal(EventDelivery{Payload: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	var dm map[string]any
	if err := jsonv2.Unmarshal(d, &dm); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"id", "name", "emitter", "emitted_at", "attempt", "payload"} {
		if _, ok := dm[k]; !ok {
			t.Errorf("EventDelivery lacks key %q: %s", k, d)
		}
	}
	if _, ok := dm["key"]; ok {
		t.Errorf("empty key is marshaled: %s", d)
	}
	var m Manifest
	in := `{"emits":[{"name":"emitter.ping","schema":{"type":"object"}}],"subscribes":["other.pong"]}`
	if err := jsonv2.Unmarshal([]byte(in), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Emits) != 1 || m.Emits[0].Name != "emitter.ping" || string(m.Emits[0].Schema) != `{"type":"object"}` {
		t.Errorf("emits not decoded: %+v", m.Emits)
	}
	if len(m.Subscribes) != 1 || m.Subscribes[0] != "other.pong" {
		t.Errorf("subscribes not decoded: %v", m.Subscribes)
	}
	b, err := jsonv2.Marshal(Manifest{Name: "x"})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := jsonv2.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"emits", "subscribes"} {
		if _, ok := got[k]; ok {
			t.Errorf("empty manifest marshals %q", k)
		}
	}
}
