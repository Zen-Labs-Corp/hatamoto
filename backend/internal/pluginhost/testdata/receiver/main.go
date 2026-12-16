//go:build wasip1

// Command receiver is the test plugin that subscribes to emitter.ping: it
// keeps the last payload it got in kv under "last" and fails while kv "fail"
// is set.
package main

import (
	"errors"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func main() {}

func init() {
	guest.OnEvent("emitter.ping", func(d sdk.EventDelivery) error {
		var flag struct {
			Found bool `json:"found"`
		}
		if err := guest.Call(sdk.FnKVGet, map[string]string{"key": "fail"}, &flag); err != nil {
			return err
		}
		if flag.Found {
			return errors.New("failing on demand")
		}
		return guest.Call(sdk.FnKVSet, map[string]any{"key": "last", "value": d.Payload}, nil)
	})
}

//go:wasmexport on_event_emitter_ping
func onEventEmitterPing() int32 { return guest.Run("on_event_emitter_ping") }
