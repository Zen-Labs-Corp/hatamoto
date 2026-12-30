package packages

import "testing"

// TestFirstPartyListShape guards the list: no duplicates, not empty, and the
// first-party plugins the registry builds must be on it (the registry refuses
// a first-party manifest whose name is missing here).
func TestFirstPartyListShape(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range FirstPartyPlugins {
		if seen[name] {
			t.Errorf("first_party_plugins.txt lists %q twice", name)
		}
		seen[name] = true
	}
	if len(seen) == 0 {
		t.Fatal("first-party list is empty")
	}
	for _, want := range []string{"fixtures", "members", "event-tickets"} {
		if !seen[want] {
			t.Errorf("first_party_plugins.txt must list %q (a first-party plugin in the registry)", want)
		}
	}
}
