package adminpath

import "testing"

func TestRedirectPathRefusal(t *testing.T) {
	for _, p := range []string{"/", "/go", "/go/", "/start/x", "/a/key.txt"} {
		if r := RedirectPathRefusal(p); r != "" {
			t.Errorf("%q refused: %s", p, r)
		}
	}
	for _, p := range []string{
		"/admin", "/admin/x", "/api", "/p/x", "/media/a", "/.well-known/x", "/health", "/robots.txt",
		"/sitemap-a.xml", "/key.txt", "/feed", "/plugin-ui", "/auth", "/-/edit", "/favicon.ico",
		"/icon-192.png", "/forms/x", "/mcp", "/uploads/a", "/sitemap.xsl",
		"/locale", "/locale/x", "/oauth", "/oauth/register",
	} {
		if RedirectPathRefusal(p) == "" {
			t.Errorf("%q allowed", p)
		}
	}
}

// /oauth is guarded by redirectOwned only. Reserving it would stop an install
// whose admin address or PUBLIC_API_PREFIX sits under /oauth from booting.
func TestOAuthIsRedirectOwnedNotReserved(t *testing.T) {
	for _, r := range ReservedPrefixes {
		if r == "oauth" {
			t.Fatal("oauth must not be in ReservedPrefixes (see redirectOwned)")
		}
	}
	if RedirectPathRefusal("/oauth/callback") == "" {
		t.Error("/oauth/callback allowed for a plugin")
	}
}
