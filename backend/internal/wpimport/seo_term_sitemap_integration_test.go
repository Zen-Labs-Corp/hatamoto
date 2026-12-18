//go:build integration

package wpimport

import (
	"context"
	"testing"
)

// The live read sees category archives in the old sitemap: an empty site
// gets taxonomy sitemaps on, a site with content gets a "would change" row.
func TestSEOImportTermSitemap_Integration(t *testing.T) {
	d, _ := newSEODeps(t)
	ctx := context.Background()
	for _, mode := range []SiteMode{ModeEmpty, ModeExisting} {
		d.SEO.Invalidate()
		if _, err := d.DB.Pool().Exec(ctx, `DELETE FROM hatamoto_seo_settings`); err != nil {
			t.Fatal(err)
		}
		d.SEO.Invalidate()
		r := seoRunner(t, d, "http://127.0.0.1:1", mode, Options{})
		r.dump.OldURLs = []string{"http://127.0.0.1:1/about/", "http://127.0.0.1:1/category/tips/"}
		r.dump.Terms = []Term{{Taxonomy: "category", Slug: "tips", Link: "http://127.0.0.1:1/category/tips/"}}
		if err := r.importSEO(ctx); err != nil {
			t.Fatal(err)
		}
		got, err := d.SEO.Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if r.res.SEO == nil {
			t.Errorf("%s: no SEO result, taxonomy sitemaps = %v", mode, got.Sitemap.Taxonomy)
			continue
		}
		rows := r.res.SEO.Applied
		if mode == ModeExisting {
			rows = r.res.SEO.Would
		}
		var found bool
		for _, row := range rows {
			found = found || (row.Key == "sitemap.taxonomy" && row.Value == "Yes")
		}
		if !found {
			t.Errorf("%s: no sitemap.taxonomy row: %+v", mode, r.res.SEO)
		}
		if want := mode == ModeEmpty; got.Sitemap.Taxonomy != want {
			t.Errorf("%s: taxonomy sitemaps = %v, want %v", mode, got.Sitemap.Taxonomy, want)
		}
	}
}
