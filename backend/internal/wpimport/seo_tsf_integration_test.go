//go:build integration

package wpimport

import (
	"fmt"
	"testing"
)

// tsfWXR has three pages that carry only The SEO Framework's post meta.
func tsfWXR() string {
	meta := func(kv ...string) string {
		out := ""
		for i := 0; i+1 < len(kv); i += 2 {
			out += `<wp:postmeta><wp:meta_key><![CDATA[` + kv[i] + `]]></wp:meta_key><wp:meta_value><![CDATA[` + kv[i+1] + `]]></wp:meta_value></wp:postmeta>`
		}
		return out
	}
	page := func(id int, slug, meta string) string {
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
 <title>TSF Site</title><link>https://old.example.test</link><description>Fixture</description><language>en-US</language>
 <wp:base_site_url>https://old.example.test</wp:base_site_url>
` + page(71, "lawn-mowing", meta("_genesis_title", "Lawn Mowing Service", "_genesis_description", "Weekly mowing, edges trimmed.")) +
		page(72, "home-page", meta("_genesis_title", "Garden Care on the North Side", "_tsf_title_no_blogname", "1")) +
		page(73, "thank-you", meta("_genesis_noindex", "1")) +
		`</channel>
</rss>`
}

// A WXR export of a site that runs The SEO Framework brings its per-page
// title, description and noindex across.
func TestImportTSFMeta_Integration(t *testing.T) {
	e := newACFEnv(t, tsfWXR())
	e.run()
	if e.dump.Detect.SEOPlugin != "tsf" {
		t.Errorf("detected SEO plugin = %q, want tsf", e.dump.Detect.SEOPlugin)
	}

	if a := e.attrs("71"); a["meta_title"] != "Lawn Mowing Service" || a["meta_title_exact"] != nil || a["meta_description"] != "Weekly mowing, edges trimmed." {
		t.Errorf("page 71 attrs = %v", a)
	}
	if a := e.attrs("72"); a["meta_title"] != "Garden Care on the North Side" || a["meta_title_exact"] != true {
		t.Errorf("page 72 attrs = %v", a)
	}
	if a := e.attrs("73"); a["no_index"] != true {
		t.Errorf("page 73 attrs = %v, want no_index", a)
	}
}
