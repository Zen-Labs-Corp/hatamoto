package admin

import (
	"testing"
	"time"
)

func TestGrantAccessLabel(t *testing.T) {
	for _, tc := range []struct {
		scopes []string
		want   string
	}{
		{nil, "Read only"},
		{[]string{"read:content"}, "Read only"},
		{[]string{"read:content", "write:content"}, "Read and edit"},
	} {
		if got := grantAccessLabel(tc.scopes); got != tc.want {
			t.Errorf("grantAccessLabel(%v) = %q, want %q", tc.scopes, got, tc.want)
		}
	}
}

func TestGrantLastUsed(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	if got := grantLastUsed(now, nil); got != "Never" {
		t.Errorf("nil = %q", got)
	}
	ago := now.Add(-2 * time.Hour)
	if got := grantLastUsed(now, &ago); got != "2h ago" {
		t.Errorf("2h = %q", got)
	}
}
