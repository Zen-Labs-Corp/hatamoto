package wpimport

import (
	"testing"

	"hatamoto.dev/core/internal/seo"
)

// Rank Math, Yoast and SEOPress list category archives in their sitemaps.
// The new site serves them at the same address but leaves them out of its
// sitemap unless taxonomy sitemaps are on.
func TestOldSitemapListsTerms(t *testing.T) {
	t.Parallel()
	terms := []Term{{Taxonomy: "category", Slug: "tips", Link: "https://old.example/category/tips/"}}
	for _, tt := range []struct {
		name string
		urls []string
		want bool
	}{
		{"category listed", []string{"https://old.example/about/", "https://old.example/category/tips/"}, true},
		{"without the trailing slash", []string{"https://old.example/category/tips"}, true},
		{"only pages", []string{"https://old.example/about/"}, false},
		{"empty sitemap", nil, false},
	} {
		if got := oldSitemapListsTerms(&Dump{OldURLs: tt.urls, Terms: terms}); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
	s := seo.Defaults()
	termSitemapField().Apply(&s)
	if !s.Sitemap.Taxonomy || len(s.Validate()) != 0 {
		t.Errorf("sitemap = %+v, errors %v", s.Sitemap, s.Validate())
	}
}
