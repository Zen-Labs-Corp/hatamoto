package wpimport

import "testing"

func TestNewSourceStoreRef(t *testing.T) {
	if got := NewStore(nil, "https://A.example.test/").Ref(); got != "wordpress:https://a.example.test" {
		t.Fatalf("NewStore ref = %q", got)
	}
	if got := NewSourceStore(nil, "feed", "https://F.example.test/").Ref(); got != "feed:https://f.example.test" {
		t.Fatalf("NewSourceStore ref = %q", got)
	}
}
