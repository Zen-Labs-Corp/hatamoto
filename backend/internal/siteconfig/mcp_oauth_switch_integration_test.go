//go:build integration

package siteconfig_test

import (
	"context"
	"testing"
)

// The switch is off by default, SetMCPOAuth turns it on and off, and
// the cached Get sees each change.
func TestMCPOAuthSwitch(t *testing.T) {
	ctx := context.Background()
	s := scratchStore(t)

	cfg, err := s.Get(ctx)
	if err != nil || cfg.MCPOAuth {
		t.Fatalf("default Get().MCPOAuth = %v, %v; want false", cfg != nil && cfg.MCPOAuth, err)
	}
	for _, want := range []bool{true, false} {
		if err := s.SetMCPOAuth(ctx, want); err != nil {
			t.Fatal(err)
		}
		if cfg, err := s.Get(ctx); err != nil || cfg.MCPOAuth != want {
			t.Fatalf("Get after set(%v): PublicContentAPI = %v, %v", want, cfg != nil && cfg.MCPOAuth, err)
		}
	}
}
