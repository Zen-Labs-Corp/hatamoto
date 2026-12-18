//go:build integration

package wpimport

import (
	"context"
	"testing"
)

// The All in One SEO and SEOPress exports on an empty site: the settings are
// written and the organization name comes across, as for Rank Math.
func TestSEOImportNestedFiles_Integration(t *testing.T) {
	for _, tc := range []struct{ file, plugin string }{
		{"aioseo-settings.json", "aioseo"},
		{"seopress-settings.json", "seopress"},
	} {
		t.Run(tc.plugin, func(t *testing.T) {
			d, _ := newSEODeps(t)
			ctx := context.Background()
			f, err := parseSEOFixture(t, tc.file)
			if err != nil {
				t.Fatal(err)
			}
			r := seoRunner(t, d, "http://127.0.0.1:1", ModeEmpty, Options{NoSEOLive: true, SEOFile: f})
			r.dump.Site.Title = "Example Garden Care"
			if err := r.importSettings(ctx); err != nil {
				t.Fatal(err)
			}
			if err := r.importSEO(ctx); err != nil {
				t.Fatal(err)
			}
			got, err := d.SEO.Get(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got.Separator != "•" || got.Home != "%sitename% %sep% Lawns and hedges"+map[string]string{"aioseo": " #1", "seopress": ""}[tc.plugin]+" on the north side" ||
				got.Social.TwitterSite != "@examplegc" || got.Verification.Google != "example-google-code-123" || !got.Index.NoIndexTaxonomy["tag"] {
				t.Errorf("settings = %+v", got)
			}
			if r.res.SEO == nil || r.res.SEO.Plugin != tc.plugin || len(r.res.SEO.Sources) != 1 || r.res.SEO.Sources[0] != "file:"+tc.plugin {
				t.Errorf("result = %+v", r.res.SEO)
			}
			cur, err := d.Site.Get(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if cur.CompanyName != "Example Garden Care Pty Ltd" {
				t.Errorf("company name = %q", cur.CompanyName)
			}
		})
	}
}
