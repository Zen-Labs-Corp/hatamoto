package wpimport

import "testing"

func TestCanonicalAttr(t *testing.T) {
	t.Parallel()
	onSite := func(h string) bool { return h == "old.example.test" || h == "www.old.example.test" }
	const link = "https://old.example.test/mowing-prices/"
	for _, tc := range []struct{ name, raw, want string }{
		{"empty", "", ""},
		{"own address", "https://old.example.test/mowing-prices/", ""},
		{"own address without slash", "https://old.example.test/mowing-prices", ""},
		{"other page on the old site keeps its path", "https://old.example.test/services/lawn-mowing/", "/services/lawn-mowing/"},
		{"www variant of the old site", "https://www.old.example.test/services/lawn-mowing/", "/services/lawn-mowing/"},
		{"query kept", "https://old.example.test/services/?tab=lawns", "/services/?tab=lawns"},
		{"site path as written", "/services/lawn-mowing/", "/services/lawn-mowing/"},
		{"another site stays absolute", "https://example.org/guides/hedges/", "https://example.org/guides/hedges/"},
		{"another site with the same path", "https://example.org/mowing-prices/", "https://example.org/mowing-prices/"},
		{"relative path is refused", "services/lawn-mowing/", ""},
		{"protocol-relative other host", "//example.org/x/", ""},
		{"not http", "ftp://example.org/x/", ""},
		{"spaces", "  https://example.org/a/  ", "https://example.org/a/"},
	} {
		if got := canonicalAttr(tc.raw, link, onSite); got != tc.want {
			t.Errorf("%s: canonicalAttr(%q) = %q, want %q", tc.name, tc.raw, got, tc.want)
		}
	}
}
