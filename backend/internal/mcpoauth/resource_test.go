package mcpoauth

import "testing"

func TestResourceURLs(t *testing.T) {
	for _, tc := range []struct{ origin, resource, meta string }{
		{"https://site.example", "https://site.example/mcp", "https://site.example/.well-known/oauth-protected-resource"},
		{"https://site.example/", "https://site.example/mcp", "https://site.example/.well-known/oauth-protected-resource"},
		{" https://site.example/ ", "https://site.example/mcp", "https://site.example/.well-known/oauth-protected-resource"},
		{"", "", ""},
		{"  ", "", ""},
	} {
		if got := Resource(tc.origin); got != tc.resource {
			t.Errorf("Resource(%q) = %q, want %q", tc.origin, got, tc.resource)
		}
		if got := ResourceMetadataURL(tc.origin); got != tc.meta {
			t.Errorf("ResourceMetadataURL(%q) = %q, want %q", tc.origin, got, tc.meta)
		}
	}
}
