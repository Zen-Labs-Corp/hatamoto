//go:build wasip1

package guest

// EmitEvent publishes the declared event name with payload. key makes the emit
// idempotent: false means the same key was already stored. The event is stored
// only when the hook call that emitted it returns without an error.
func EmitEvent(name string, payload any, key string) (bool, error) {
	return EmitEventVia(Call, name, payload, key)
}
