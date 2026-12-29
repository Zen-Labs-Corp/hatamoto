package mcpoauth

import (
	"errors"
	"slices"
	"testing"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/user"
)

func TestScopePresets(t *testing.T) {
	for _, s := range []string{"*", "write:settings", "write:themes", "write:forms", "read:reports", ""} {
		if AllowedScope(s) {
			t.Errorf("%q allowed", s)
		}
	}
	for _, s := range PresetReadWrite {
		if !AllowedScope(string(s)) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range PresetRead {
		found := false
		for _, rw := range PresetReadWrite {
			found = found || rw == s
		}
		if !found {
			t.Errorf("read scope %q missing from read-write preset", s)
		}
	}
}

func TestValidScopes(t *testing.T) {
	if err := validScopes([]string{"read:entities", "write:entities"}); err != nil {
		t.Fatalf("valid list: %v", err)
	}
	for name, in := range map[string][]string{
		"empty":     nil,
		"star":      {"*"},
		"owner":     {"read:entities", "write:settings"},
		"duplicate": {"read:entities", "read:entities"},
	} {
		if err := validScopes(in); !errors.Is(err, ErrScope) {
			t.Errorf("%s: err = %v, want ErrScope", name, err)
		}
	}
}

func TestLiveScopes(t *testing.T) {
	granted := []string{"read:entities", "read:seo", "write:terms", "write:settings", "*", "write:entities"}
	cases := []struct {
		role string
		want []auth.APIKeyScope
	}{
		{string(user.RoleOwner), []auth.APIKeyScope{"read:entities", "read:seo", "write:terms", "write:entities"}},
		{string(user.RoleEditor), []auth.APIKeyScope{"read:entities", "write:entities"}},
		{"", nil},
	}
	for _, c := range cases {
		got := LiveScopes(granted, c.role)
		if c.role == "" {
			// An ended person keeps no owner-only scope.
			for _, s := range got {
				if auth.OwnerOnlyScope(s) {
					t.Errorf("empty role kept %q", s)
				}
			}
			continue
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("role %q: got %v, want %v", c.role, got, c.want)
		}
	}
}
