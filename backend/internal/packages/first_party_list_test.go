package packages

import "testing"

// notFirstParty names test fixtures and other non-plugins that must never be
// reserved as first-party plugin names.
var notFirstParty = []string{"fixtures", "fixture", "testdata", "example", "test"}

func TestFirstPartyListHasNoFixtures(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range FirstPartyPlugins {
		if seen[name] {
			t.Errorf("first_party_plugins.txt lists %q twice", name)
		}
		seen[name] = true
		for _, bad := range notFirstParty {
			if name == bad {
				t.Errorf("first_party_plugins.txt lists %q, which is a test fixture, not a plugin", name)
			}
		}
	}
	if len(seen) == 0 {
		t.Fatal("first-party list is empty")
	}
}
