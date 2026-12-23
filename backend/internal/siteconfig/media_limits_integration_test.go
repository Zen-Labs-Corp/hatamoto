//go:build integration

package siteconfig_test

import (
	"context"
	"testing"
)

// A fresh site has no owner limits; a save is read back at once, and nil
// clears a limit to the default.
func TestMediaLimits(t *testing.T) {
	ctx := context.Background()
	s := scratchStore(t)

	doc, av, err := s.MediaLimits(ctx)
	if err != nil || doc != nil || av != nil {
		t.Fatalf("default limits = %v, %v, %v; want nil, nil", doc, av, err)
	}
	eighty := 80
	if err := s.SetMediaLimits(ctx, &eighty, nil); err != nil {
		t.Fatal(err)
	}
	doc, av, err = s.MediaLimits(ctx)
	if err != nil || doc == nil || *doc != 80 || av != nil {
		t.Fatalf("after set = %v, %v, %v; want 80, nil", doc, av, err)
	}
	if err := s.SetMediaLimits(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	doc, av, err = s.MediaLimits(ctx)
	if err != nil || doc != nil || av != nil {
		t.Fatalf("after clear = %v, %v, %v; want nil, nil", doc, av, err)
	}
}
