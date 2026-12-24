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
	return seo.HasSiteName(title, site)
}

// markRenderedTitles flags the items of a REST import whose SEO title is the
// text the old site printed: REST only returns the rendered title, so one that
// lacks the old site title was not suffixed and must stay as written.
func markRenderedTitles(d *Dump) {
	site := strings.ToLower(strings.TrimSpace(d.Site.Title))
	for i := range d.Items {
		s := &d.Items[i].SEO
		s.TitleExact = s.Title != "" && site != "" && !hasSiteName(s.Title, site)
		s.TitleRendered = s.Title != ""
	}
}

// ownTitle is the SEO title to store for an item, and whether it is exact,
// from the title the import read.
//
// When the new site has another name than the old one (renamed), a title
// that carries the old site name is kept whole and exact: one that followed
// the site would end with the new name, or with both names, and a move should
// not change the titles search engines know. The owner can untick "Use this
// title exactly as written" page by page. A title without the old site name
// is stored as read, so the new site adds its own name where the old plugin
// added the old one.
//
// Otherwise only what the owner wrote is kept, so a later change of the
// separator or the site name reaches the page:
//   - "" when the title is one the new site prints by itself (defaults: the
//     item's title template and, for the front page, the home template), or
//     the item's own title next to the site name;
//   - the part before " <sep> <site>" when the title ends with the site name,
//     and the new site adds its own. A rendered title is only cut at sep, the
//     separator the new site uses, so the page prints the same title as
//     before; a typed template (WXR), which had a separator variable, is cut
//     at any;
//   - the whole title, exact, when it carries no site name.
func ownTitle(s SEO, itemTitle, site, sep string, renamed bool, defaults []string) (string, bool) {
	t := strings.TrimSpace(s.Title)
	if t == "" {
		return "", false
	}
	if renamed {
		return t, s.TitleExact || hasSiteName(t, site)
	}
	for _, d := range defaults {
		if d = strings.TrimSpace(d); d != "" && t == d {
			return "", false
		}
	}
	if s.TitleExact {
		return t, true
	}
	seps := seo.Separators
	if s.TitleRendered {
		seps = []string{sep}
	}
	own := strings.TrimSpace(itemTitle)
	if head, ok := cutSiteSuffix(t, site, seps); ok {
		if head == "" || head == own {
			return "", false
		}
		return head, false
	}
	if t == own {
		return "", false
	}
	return t, false
}

// cutSiteSuffix removes " <sep> <site>" from the end of title for one of seps.
// Case is ignored.
func cutSiteSuffix(title, site string, seps []string) (string, bool) {
	site = strings.TrimSpace(site)
	if site == "" {
		return title, false
	}
	for _, sep := range seps {
		suf := " " + sep + " " + site
		if sep != "" && len(title) > len(suf) && strings.EqualFold(title[len(title)-len(suf):], suf) {
			return strings.TrimSpace(title[:len(title)-len(suf)]), true
		}
	}
	return title, false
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
