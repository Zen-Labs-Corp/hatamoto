//go:build integration

package siteconfig_test

import (
	"context"
	"errors"
	"testing"

	"hatamoto.dev/core/internal/siteconfig"
)

// A fresh site keeps Trash for 30 days; a save is read back, and a value out of range is refused.
func TestTrashRetentionDays(t *testing.T) {
	ctx := context.Background()
	s := scratchStore(t)

	if got, err := s.TrashRetentionDays(ctx); err != nil || got != 30 {
		t.Fatalf("default = %d, %v; want 30", got, err)
	}
	if err := s.SetTrashRetentionDays(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if got, err := s.TrashRetentionDays(ctx); err != nil || got != 7 {
		t.Fatalf("after set = %d, %v; want 7", got, err)
	}
	for _, bad := range []int{0, 366} {
		if err := s.SetTrashRetentionDays(ctx, bad); !errors.Is(err, siteconfig.ErrInvalidTrashRetention) {
			t.Fatalf("Set(%d) = %v, want ErrInvalidTrashRetention", bad, err)
		}
	}
}
