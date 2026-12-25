package mcpoauth

import (
	"errors"
	"testing"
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
