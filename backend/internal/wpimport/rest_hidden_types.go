package wpimport

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// list notes a post type or taxonomy the REST API names.
func (s *RESTSource) list(name string) {
	if s.listed == nil {
		s.listed = map[string]bool{}
	}
	s.listed[name] = true
}

var (
	// coreTypeSitemapRe is the name of a post type's part of the WordPress
	// core sitemap: wp-sitemap-posts-testimonial-1.xml.
	coreTypeSitemapRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`/wp-sitemap-posts-([a-z0-9_-]+)-[0-9]+\.xml$`)
	})
	// pluginTypeSitemapRe is the name SEO plugins (Yoast, Rank Math, All in
	// One SEO, SEOPress) give a type's or a taxonomy's sitemap:
	// testimonial-sitemap.xml, testimonial-sitemap2.xml.
	pluginTypeSitemapRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`/([a-z0-9_-]+)-sitemap[0-9]*\.xml$`)
	})
)

// pluginSitemapNotType are the sitemaps of SEO plugins that hold no post type.
var pluginSitemapNotType = map[string]bool{
	"author": true, "category": true, "post_tag": true, "local": true, "news": true, "video": true, "image": true,
	"page": true, "post": true, "main": true, "misc": true,
}

// sitemapType is the post type a sub-sitemap lists, "" when its name says
// none. An SEO plugin names a taxonomy's sitemap the same way, so the caller
// leaves out the taxonomies the REST API lists.
func sitemapType(loc string) string {
	u, err := url.Parse(loc)
	if err != nil {
		return ""
	}
	p := strings.ToLower(u.Path)
	if m := coreTypeSitemapRe().FindStringSubmatch(p); m != nil {
		return m[1]
	}
	if q := u.Query().Get("sitemap"); q != "" { // plain permalinks: ?sitemap=posts&sitemap-subtype=testimonial
		if q == "posts" {
			return strings.ToLower(u.Query().Get("sitemap-subtype"))
		}
		return ""
	}
	if m := pluginTypeSitemapRe().FindStringSubmatch(p); m != nil && !pluginSitemapNotType[m[1]] {
		return m[1]
	}
	return ""
}

// hiddenTypes warns about the post types WordPress publishes (its sitemap lists
// their entries) that the REST API does not show: a type registered with
// show_in_rest off, as CPT UI and older plugins allow. An import from the
// site's address cannot read them, so they vanished, and the URL audit called
// their old addresses "answers 404" with no reason. An export file has them.
func (s *RESTSource) hiddenTypes(d *Dump) {
	if len(s.listed) == 0 {
		return // the type list could not be read: every type would look hidden
	}
	byType := map[string][]string{}
	for loc, urls := range s.sitemaps {
		typ := sitemapType(loc)
		if typ == "" || s.listed[typ] || skipType(typ) || len(urls) == 0 {
			continue
		}
		byType[typ] = append(byType[typ], urls...)
	}
	if len(byType) == 0 {
		return
	}
	if d.HiddenTypeURLs == nil {
		d.HiddenTypeURLs = map[string]string{}
	}
	types := make([]string, 0, len(byType))
	for t := range byType {
		types = append(types, t)
	}
	sort.Strings(types)
	for _, t := range types {
		urls := byType[t]
		for _, u := range urls {
			d.HiddenTypeURLs[normPath(pathOf(u))] = t
		}
		d.Warnings = append(d.Warnings, hiddenTypeWarning(t, len(urls), pathOf(urls[0])))
	}
}

// hiddenTypeWarning is the scan line for a post type the REST API hides.
func hiddenTypeWarning(typ string, n int, example string) string {
	entries := fmt.Sprintf("%d %q entries", n, typ)
	if n == 1 {
		entries = fmt.Sprintf("1 %q entry", typ)
	}
	return fmt.Sprintf("The old sitemap lists %s (such as %s), but the WordPress REST API does not show the type %q, "+
		"so an import from the site's address leaves them out and their addresses will answer 404. "+
		"To bring them, import an export file instead (in WordPress: Tools > Export > All content).", entries, example, typ)
}

// explainHiddenTypes gives the audit failures at the addresses of a type the
// REST API hides their reason, in place of a bare "answers 404".
func (a *AuditResult) explainHiddenTypes(hidden map[string]string) {
	if a == nil || len(hidden) == 0 {
		return
	}
	for i, f := range a.Failures {
		if typ, ok := hidden[normPath(pathOf(f.URL))]; ok && f.Status == 404 {
			a.Failures[i].Reason = fmt.Sprintf("not imported: the WordPress REST API does not show the type %q; an export file brings it", typ)
		}
	}
}
