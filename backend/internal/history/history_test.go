package history

import (
	"context"
	"testing"
	"time"
)

func TestKinds(t *testing.T) {
	ks := Kinds()
	if len(ks) != 10 {
		t.Fatalf("kinds = %d, want 10", len(ks))
	}
	seen := map[Kind]bool{}
	for _, k := range ks {
		if !k.Valid() || seen[k] {
			t.Errorf("kind %q invalid or duplicated", k)
		}
		seen[k] = true
	}
	if Kind("nope").Valid() || Kind("").Valid() {
		t.Error("unknown kind reported valid")
	}
	ks[0] = "x"
	if Kinds()[0] == "x" {
		t.Error("Kinds returns shared slice")
	}
}

func TestShortCircuitsWithoutDB(t *testing.T) {
	s := NewStore(nil)
	ctx := context.Background()
	if ok, err := s.MediaReferenced(ctx, "m", []string{"", ""}); ok || err != nil {
		t.Errorf("MediaReferenced = %v, %v", ok, err)
	}
	if n, err := s.Prune(ctx, time.Time{}); n != 0 || err != nil {
		t.Errorf("Prune = %d, %v", n, err)
	}
}
