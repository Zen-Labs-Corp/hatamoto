//go:build integration

package wpimport

import (
	"fmt"
	"testing"
)

// canonicalWXR has four Yoast pages: one whose canonical names another page
// of the old site, one whose canonical is on another site, one whose canonical
// is its own address, and one with a canonical and no other SEO value.
func canonicalWXR() string {
	page := func(id int, slug, canonical, desc string) string {
		meta := `<wp:postmeta><wp:meta_key><![CDATA[_yoast_wpseo_canonical]]></wp:meta_key><wp:meta_value><![CDATA[` + canonical + `]]></wp:meta_value></wp:postmeta>`
		if desc != "" {
			meta += `<wp:postmeta><wp:meta_key><![CDATA[_yoast_wpseo_metadesc]]></wp:meta_key><wp:meta_value><![CDATA[` + desc + `]]></wp:meta_value></wp:postmeta>`
		}
		return fmt.Sprintf(` <item>
  <title>%[2]s</title><link>https://old.example.test/%[2]s/</link>
  <content:encoded><![CDATA[<p>Body of %[2]s.</p>]]></content:encoded>
  <wp:post_id>%[1]d</wp:post_id><wp:post_date_gmt><![CDATA[2025-03-01 09:00:00]]></wp:post_date_gmt><wp:post_modified_gmt><![CDATA[2025-03-02 09:00:00]]></wp:post_modified_gmt>
  <wp:post_name><![CDATA[%[2]s]]></wp:post_name><wp:status><![CDATA[publish]]></wp:status><wp:post_parent>0</wp:post_parent><wp:menu_order>0</wp:menu_order><wp:post_type><![CDATA[page]]></wp:post_type>
  %[3]s
 </item>
`, id, slug, meta)
	}
	return `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:content="http://purl.org/rss/1.0/modules/content/"
 xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Canonical Site</title><link>https://old.example.test</link><description>Fixture</description><language>en-US</language>
 <wp:base_site_url>https://old.example.test</wp:base_site_url>
` + page(61, "mowing-prices", "https://old.example.test/lawn-mowing/", "Prices for lawns.") +
		page(62, "hedge-guide", "https://example.org/guides/hedges/", "Hedges and nesting birds.") +
		page(63, "contact-us", "https://old.example.test/contact-us/", "Call us.") +
		page(64, "old-offer", "https://old.example.test/lawn-mowing/", "") +
		`</channel>
</rss>`
}

// The SEO plugin's canonical reaches the attribute the SEO panel edits and
// the page head prints (canonical_url).
func TestImportSEOCanonical_Integration(t *testing.T) {
	e := newACFEnv(t, canonicalWXR())
	e.run()

	for _, tc := range []struct {
		id, want string
	}{
		{"61", "/lawn-mowing/"},
		{"62", "https://example.org/guides/hedges/"},
		{"63", ""},
		{"64", "/lawn-mowing/"},
	} {
		a := e.attrs(tc.id)
		got, _ := a["canonical_url"].(string)
		if got != tc.want {
			t.Errorf("page %s: canonical_url = %q, want %q (attrs %v)", tc.id, got, tc.want, a)
		}
		if seo, ok := a["seo"].(map[string]any); ok && seo["canonical"] != nil {
			t.Errorf("page %s: canonical still stored as seo.canonical: %v", tc.id, seo)
		}
	}
}
