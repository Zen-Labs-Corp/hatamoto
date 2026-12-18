package wpimport

import (
	"net/url"
	"strings"

	"hatamoto.dev/core/internal/seo"
)

// canonicalAttr turns the canonical address an SEO plugin held for an item
// into the canonical_url attribute, the value the SEO panel edits and the page
// head prints. It returns "" when there is nothing to keep: no canonical, one
// that is the item's own address (the page prints its own), or one the head
// could not print. A canonical on the old site keeps only its path and query,
// so it names this site once the domain moves; one on another site is kept as
// it is.
func canonicalAttr(raw, itemLink string, onSite func(host string) bool) string {
	c := strings.TrimSpace(raw)
	if c == "" {
		return ""
	}
	u, err := url.Parse(c)
	if err != nil || (u.Host == "" && !strings.HasPrefix(c, "/")) {
		return ""
	}
	if u.Host != "" && !onSite(strings.ToLower(u.Hostname())) {
		if !seo.ValidCanonical(c) {
			return ""
		}
		return c
	}
	if normPath(u.Path) == normPath(pathOf(itemLink)) {
		return ""
	}
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	if !seo.ValidCanonical(p) {
		return ""
	}
	return p
}
