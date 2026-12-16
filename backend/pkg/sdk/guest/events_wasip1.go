//go:build wasip1

package guest

// EmitEvent publishes the declared event name with payload. key makes the emit
// idempotent. The result is true when the emit is accepted for this call and
// false for a key already emitted in the same call; a key stored by an earlier
// call is dropped silently after the call. The event is stored
// only when the hook call that emitted it returns without an error.
func EmitEvent(name string, payload any, key string) (bool, error) {
	return EmitEventVia(Call, name, payload, key)
}
