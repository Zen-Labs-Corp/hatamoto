package wpimport

import (
	"regexp"
	"strings"
)

// aioseoTagRe matches an AIOSEO #tag (#post_title, #separator_sa, #tagline).
var aioseoTagRe = regexp.MustCompile(`#[a-z]+(?:_[a-z]+)+|#tagline`)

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

// markRenderedTitles flags the items of a REST import whose SEO title is the
// text the old site printed: REST only returns the rendered title, so one that
// lacks the old site title was not suffixed and must stay as written.
func markRenderedTitles(d *Dump) {
	site := strings.ToLower(strings.TrimSpace(d.Site.Title))
	for i := range d.Items {
		s := &d.Items[i].SEO
		s.TitleExact = s.Title != "" && site != "" && !strings.Contains(strings.ToLower(s.Title), site)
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
