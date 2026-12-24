package wpimport

import (
	"strings"
	"testing"
)

// What each plugin writes to post meta, read from an export file.
func TestSEOFromMetaOfExportFiles(t *testing.T) {
	site, it := Site{Title: "Example Cycles", Tagline: "Bikes sold and fixed"}, Item{Title: "Repairs"}
	cases := []struct {
		name string
		meta map[string]string
		want SEO
	}{
		{"Rank Math, a canonical only", map[string]string{"rank_math_canonical_url": "https://a.example/x/"}, SEO{Source: "rankmath", Canonical: "https://a.example/x/"}},
		{"SEOPress, a canonical only", map[string]string{"_seopress_robots_canonical": "https://a.example/x/"}, SEO{Source: "seopress", Canonical: "https://a.example/x/"}},
		{"All in One SEO tags", map[string]string{"_aioseo_title": "#post_title in Town #separator_sa #site_title", "_aioseo_description": "#tagline. Ask for #1 or #bikes."},
			SEO{Source: "aioseo", Title: "Repairs in Town - Example Cycles", Description: "Bikes sold and fixed. Ask for #1 or #bikes."}},
		{"Slim SEO", map[string]string{"slim_seo": `a:2:{s:5:"title";s:45:"{{ post.title }} now {{ sep }} {{ site.title }}";s:11:"description";s:5:"Fixed";}`},
			SEO{Source: "slimseo", Title: "Repairs now - Example Cycles", Description: "Fixed"}},
		{"Slim SEO, noindex", map[string]string{"slim_seo": `a:1:{s:7:"noindex";i:1;}`}, SEO{Source: "slimseo", NoIndex: true}},
		{"Slim SEO, a broken value", map[string]string{"slim_seo": `a:1:{s:7:"noin`}, SEO{}},
	}
	for _, c := range cases {
		if c.name == "Slim SEO" { // the length prefix counts bytes
			c.meta["slim_seo"] = strings.Replace(c.meta["slim_seo"], "s:45:", "s:47:", 1)
		}
		if got := seoFromMeta(c.meta, site, it); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// The scan names Slim SEO, and says what an All in One SEO export leaves out.
func TestParseWXRNamesSEOPlugins(t *testing.T) {
	for key, want := range map[string]string{"slim_seo": "slimseo", "_aioseo_title": "aioseo"} {
		d, err := ParseWXR(strings.NewReader(`<?xml version="1.0"?><rss xmlns:wp="http://wordpress.org/export/1.2/"><channel><title>T</title><link>https://old.example</link>
<item><title>A</title><wp:post_id>1</wp:post_id><wp:post_name>a</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>
<wp:postmeta><wp:meta_key>`+key+`</wp:meta_key><wp:meta_value>a:1:{s:7:"noindex";i:1;}</wp:meta_value></wp:postmeta></item></channel></rss>`), WXROptions{})
		if err != nil {
			t.Fatal(err)
		}
		if d.Detect.SEOPlugin != want || strings.Contains(strings.Join(d.Warnings, " "), aioseoFileNote) != (want == "aioseo") {
			t.Errorf("%s: plugin %q, warnings %q", key, d.Detect.SEOPlugin, d.Warnings)
		}
	}
}

// The organisation name defaults to a tag, which is not a name.
func TestAIOSEOOrganisationNameTag(t *testing.T) {
	for name, want := range map[string]any{"#site_title": nil, "Example Cycles Ltd": "Example Cycles Ltd"} {
		v := aioseoValues(map[string]any{"searchAppearance": map[string]any{"global": map[string]any{"schema": map[string]any{"siteRepresents": "organization", "organizationName": name}}}})
		if v["org_name"] != want {
			t.Errorf("%s: %v, want %v", name, v["org_name"], want)
		}
	}
}
