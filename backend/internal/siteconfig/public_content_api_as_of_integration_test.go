//go:build integration

package siteconfig_test

import (
	"context"
	"testing"
)

// The ?as_of switch is off by default, moves independently of the API switch, and the
// cached Get sees each change.
func TestPublicContentAPIAsOfSwitch(t *testing.T) {
	ctx := context.Background()
	s := scratchStore(t)

	cfg, err := s.Get(ctx)
	if err != nil || cfg.PublicContentAPIAsOf {
		t.Fatalf("default Get().PublicContentAPIAsOf = %v, %v; want false", cfg != nil && cfg.PublicContentAPIAsOf, err)
	}
	if err := s.SetPublicContentAPI(ctx, true); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		if err := s.SetPublicContentAPIAsOf(ctx, want); err != nil {
			t.Fatal(err)
		}
		cfg, err := s.Get(ctx)
		if err != nil || cfg.PublicContentAPIAsOf != want || !cfg.PublicContentAPI {
			t.Fatalf("Get after set(%v): as_of=%v api=%v, %v", want, cfg != nil && cfg.PublicContentAPIAsOf, cfg != nil && cfg.PublicContentAPI, err)
		}
	}
}
