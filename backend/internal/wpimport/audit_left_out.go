package wpimport

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
)

// sitemapPostTypeRe reads the post type from the name of a sitemap that lists
// one: WordPress's wp-sitemap-posts-<type>-1.xml, <type>-sitemap.xml or
// <type>-sitemap2.xml of Yoast, Rank Math, All in One SEO and SEOPress, and
// Slim SEO's sitemap-post-type-<type>.xml.
var sitemapPostTypeRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^(?:wp-sitemap-posts-([a-z0-9_-]+)-\d+|([a-z0-9_-]+)-sitemap\d*|sitemap-post-type-([a-z0-9_-]+))\.xml$`)
})

// sitemapPostType is the post type a sitemap lists, "" when its address does
// not say. WordPress on plain permalinks names it in the query.
func sitemapPostType(loc string) string {
	u, err := url.Parse(loc)
	if err != nil {
		return ""
	}
	if q := u.Query(); q.Get("sitemap") == "posts" {
		return q.Get("sitemap-subtype")
	}
	m := sitemapPostTypeRe().FindStringSubmatch(strings.ToLower(path.Base(u.Path)))
	if m == nil {
		return ""
	}
	return firstNonEmpty(m[1], m[2], m[3])
}

// formPluginURLs maps the old addresses that the sitemaps of a form plugin's
// own post type list (sitemaps: sub-sitemap -> its addresses) to what each one
// is, "MetForm form", by path; nil when there are none. The import leaves
// those records out on purpose.
func formPluginURLs(sitemaps map[string][]string) map[string]string {
	var out map[string]string
	for loc, urls := range sitemaps {
		what := formPluginType[sitemapPostType(loc)]
		if what == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		for _, u := range urls {
			out[normPath(pathOf(u))] = what
		}
	}
	return out
}
