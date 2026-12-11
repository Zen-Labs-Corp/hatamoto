//go:build wasip1

// Command cronread is the test plugin of runs that read their own storage: the
// fetch phase finishes at once, the transform phase calls kv.get and fails the
// run with the host's error if the call is refused.
package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func main() {}

func init() {
	guest.OnRunStep(func(step sdk.RunStep) (sdk.RunStepResult, error) {
		if step.Phase == sdk.RunPhaseTransform {
			var out struct {
				Found bool `json:"found"`
			}
			if err := guest.Call(sdk.FnKVGet, map[string]string{"key": "k"}, &out); err != nil {
				return sdk.RunStepResult{}, guest.RunFailHost("kv.get: " + err.Error())
			}
		}
		return sdk.RunStepResult{}, guest.RunFinishHost(nil)
	})
}

//go:wasmexport on_run_step
func onRunStep() int32 { return guest.Run(sdk.RunStepExport) }
