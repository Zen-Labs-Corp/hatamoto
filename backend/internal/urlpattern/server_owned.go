package urlpattern

import "strings"

// ServerOwned reports whether the server answers path itself, so neither a
// page nor a redirect there is ever reached: the API, the admin and its
// sign-in, and a few single addresses that only exist without a trailing
// slash. slash is the site's trailing slash setting: with it on, a page is
// linked as /health/, which is free. The server test
// TestServerOwnedMatchesTheRoutes compares it with the real routes.
func ServerOwned(path string, slash bool) bool {
	first, rest, nested := strings.Cut(strings.Trim(path, "/"), "/")
	switch first {
	case "api", "admin", "auth", "plugin-ui":
		return true
	case "health", "ready", "mcp":
		return !slash && !nested
	case "preview", "fonts":
		return !slash && nested && !strings.Contains(rest, "/")
	}
	return false
}
