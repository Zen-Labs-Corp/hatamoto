package wpimport

import "hatamoto.dev/core/internal/seo"

// oldSitemapListsTerms reports whether the old site's sitemap listed any
// category, tag or other term archive of the imported terms.
func oldSitemapListsTerms(d *Dump) bool {
	if len(d.OldURLs) == 0 || len(d.Terms) == 0 {
		return false
	}
	listed := make(map[string]bool, len(d.OldURLs))
	for _, u := range d.OldURLs {
		listed[normPath(pathOf(u))] = true
	}
	for _, t := range d.Terms {
		if t.Link != "" && listed[normPath(pathOf(t.Link))] {
			return true
		}
	}
	return false
}

// termSitemapField turns on the taxonomy sitemaps: the old sitemap listed
// term archives, and the new site serves them at the same addresses but
// leaves them out of its sitemap by default.
func termSitemapField() seoField {
	return seoField{Key: "sitemap.taxonomy", Label: "Taxonomy sitemaps (the old sitemap listed category or tag archives)", Path: "sitemap",
		Apply: func(s *seo.Settings) { s.Sitemap.Taxonomy = true },
		Show:  func(s seo.Settings) string { return yesNo(s.Sitemap.Taxonomy) }}
}
