package wpimport

import (
	"regexp"
	"strings"

	"hatamoto.dev/core/internal/seo"
)

// aioseoTagRe matches an AIOSEO #tag (#post_title, #separator_sa, #tagline,
// #categories). The leading group keeps an HTML character reference (&#x2013;)
// from matching.
var aioseoTagRe = regexp.MustCompile(`(^|[^&])#[a-z_]+`)

// titleHasSiteToken reports whether a raw SEO title template inserts the site
// name (Yoast %%sitename%%, Rank Math and SEOPress %sitename%, AIOSEO
// #site_title). A title without one was written to be the whole <title>.
func titleHasSiteToken(raw string) bool {
	if strings.Contains(raw, "#site_title") {
		return true
	}
	for _, m := range varRe.FindAllString(raw, -1) {
		switch strings.Trim(m, "%") {
		case "sitename", "sitetitle", "site_title":
			return true
		}
	}
	return false
}

// hasSiteName reports whether a rendered title starts or ends with the site
// name next to a separator, or is the site name: the shapes a title template
// produces. A site name in the middle of a word or phrase does not count.
func hasSiteName(title, site string) bool {
	title, site = strings.ToLower(title), strings.ToLower(site)
	if title == site || seo.HasSiteSuffix(title, site) {
		return true
	}
	for _, sep := range []string{" | ", " - ", " – ", " — ", " · ", " : "} {
		if strings.HasPrefix(title, site+sep) {
			return true
		}
	}
	return false
}

// markRenderedTitles flags the items of a REST import whose SEO title is the
// text the old site printed: REST only returns the rendered title, so one that
// lacks the old site title was not suffixed and must stay as written.
func markRenderedTitles(d *Dump) {
	site := strings.ToLower(strings.TrimSpace(d.Site.Title))
	for i := range d.Items {
		s := &d.Items[i].SEO
		s.TitleExact = s.Title != "" && site != "" && !hasSiteName(s.Title, site)
	}
}

// putSEOTitle writes meta_title and, when the title is exact, meta_title_exact.
func putSEOTitle(attrs map[string]any, s SEO) {
	if s.Title == "" {
		return
	}
	attrs["meta_title"] = s.Title
	if s.TitleExact {
		attrs["meta_title_exact"] = true
	}
}
