//go:build integration

package siteconfig_test

import (
	"context"
	"errors"
	"testing"

	"hatamoto.dev/core/internal/siteconfig"
)

// The admin default is empty at first, SetAdminLanguage stores the normalized
// tag, "" clears it and an invalid tag changes nothing.
func TestAdminLanguage(t *testing.T) {
	ctx := context.Background()
	s := scratchStore(t)

	get := func() string {
		t.Helper()
		cfg, err := s.Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return cfg.AdminLanguage
	}
	if got := get(); got != "" {
		t.Fatalf("default AdminLanguage = %q, want empty", got)
	}
	if err := s.SetAdminLanguage(ctx, "en-arab-xb"); err != nil {
		t.Fatal(err)
	}
	if got := get(); got != "en-Arab-XB" {
		t.Fatalf("AdminLanguage = %q, want en-Arab-XB", got)
	}
	if err := s.SetAdminLanguage(ctx, "not a tag!"); !errors.Is(err, siteconfig.ErrInvalidAdminLanguage) {
		t.Fatalf("invalid tag err = %v", err)
	}
	if got := get(); got != "en-Arab-XB" {
		t.Fatalf("invalid tag changed the value: %q", got)
	}
	if err := s.SetAdminLanguage(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if got := get(); got != "" {
		t.Fatalf("AdminLanguage after clear = %q", got)
	}
}
