package urlpattern

import "testing"

func TestServerOwned(t *testing.T) {
	for _, tc := range []struct {
		path           string
		slash, noSlash bool // want with the trailing slash setting on and off
	}{
		{"/api", true, true}, {"/api/", true, true}, {"/api/docs", true, true}, {"/admin/team", true, true}, {"/auth/artists", true, true}, {"/plugin-ui/x", true, true},
		{"/health", false, true}, {"/ready/", false, true}, {"/mcp", false, true}, {"/health/tips", false, false},
		{"/preview", false, false}, {"/preview/sale", false, true}, {"/preview/sale/more", false, false}, {"/fonts/serif", false, true},
		{"/media", false, false}, {"/media/press", false, false}, {"/api-page", false, false}, {"/apiary", false, false}, {"/about/api", false, false}, {"/", false, false}, {"", false, false},
	} {
		if got := ServerOwned(tc.path, true); got != tc.slash {
			t.Errorf("ServerOwned(%q, slash on) = %v, want %v", tc.path, got, tc.slash)
		}
		if got := ServerOwned(tc.path, false); got != tc.noSlash {
			t.Errorf("ServerOwned(%q, slash off) = %v, want %v", tc.path, got, tc.noSlash)
		}
	}
}
