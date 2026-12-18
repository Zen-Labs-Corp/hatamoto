package wpimport

import "testing"

func TestUnderHome(t *testing.T) {
	for _, c := range []struct{ p, home, want string }{
		{"/wp/%postname%/", "/wp", "/%postname%/"},
		{"/wp/journal", "/wp", "/journal"},
		{"/wp", "/wp", "/"},
		{"/wp/", "/wp", "/"},
		{"/wpx/journal", "/wp", "/wpx/journal"},
		{"/journal", "", "/journal"},
		{"/blog/%postname%/", "/wp", "/blog/%postname%/"},
	} {
		if got := underHome(c.p, c.home); got != c.want {
			t.Errorf("underHome(%q, %q) = %q, want %q", c.p, c.home, got, c.want)
		}
	}
	for in, want := range map[string]string{"https://x.test/wp/": "/wp", "https://x.test": "", "https://x.test/": "", "https://x.test/a/b": "/a/b"} {
		if got := homePathOf(in); got != want {
			t.Errorf("homePathOf(%q) = %q, want %q", in, got, want)
		}
	}
}
