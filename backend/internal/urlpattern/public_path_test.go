package urlpattern

import "testing"

func TestPublicPath(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"/about", "/about/"},
		{"/about/", "/about/"},
		{"/", "/"},
		{"", ""},
		{"/feed.xml", "/feed.xml"},
		{"/v1.2", "/v1.2"},
		{"/blog?page=2", "/blog/?page=2"},
		{"/a#x", "/a/#x"},
		{"https://x/a", "https://x/a"},
		{"//h/a", "//h/a"},
		{"mailto:a", "mailto:a"},
		{"#", "#"},
		{"rel/a", "rel/a"},
	}
	for _, tt := range tests {
		if got := PublicPath(tt.in, true); got != tt.want {
			t.Errorf("PublicPath(%q, true) = %q, want %q", tt.in, got, tt.want)
		}
		if got := PublicPath(tt.in, false); got != tt.in {
			t.Errorf("PublicPath(%q, false) = %q, want unchanged", tt.in, got)
		}
	}
}
