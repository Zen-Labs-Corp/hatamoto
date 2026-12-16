//go:build wasip1

// Command emitter is the test plugin that emits events: its entity.created
// handler emits emitter.ping with the entity's name as the key. An entity named
// "fail" makes the handler fail after it emitted, so the host must drop the
// event.
package main

import (
	"errors"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func main() {}

func init() {
	guest.OnAction(sdk.EntityCreated, func(ev sdk.EntityEvent) error {
		payload := map[string]any{"email": "a@example.com", "count": 3}
		if _, err := guest.EmitEvent("emitter.ping", payload, ev.Slug); err != nil {
			return err
		}
		if ev.Name == "fail" {
			return errors.New("failing on demand")
		}
		return nil
	})
}

//go:wasmexport on_entity_created
func onEntityCreated() int32 { return guest.Run("on_entity_created") }
