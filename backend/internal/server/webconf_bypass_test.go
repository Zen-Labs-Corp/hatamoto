package server

import (
	"slices"
	"testing"

	"hatamoto.dev/core/internal/webconf"
)

// The generated web server configs must pass the cookies this package reads to
// Hatamoto; a rename here without the generator would serve stale files.
func TestWebconfBypassesTheServerCookies(t *testing.T) {
	t.Parallel()
	got := webconf.BypassCookies()
	for _, c := range []string{previewCookie, asOfCookie, previewSiteCookie, branchCookie} {
		if !slices.Contains(got, c) {
			t.Errorf("webconf.BypassCookies() = %v, lacks %q", got, c)
		}
	}
}
