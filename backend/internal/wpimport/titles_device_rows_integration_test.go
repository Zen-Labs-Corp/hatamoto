//go:build integration

package wpimport

import (
	"fmt"
	"strings"
	"testing"
)

// titlesDeviceRowsWXR has three pages: a Yoast title without the site name, one
// with it, and a WPBakery page with a desktop-hidden row and a mobile-hidden twin.
func titlesDeviceRowsWXR() string {
	page := func(id int, title, content, meta string) string {
		return fmt.Sprintf(` <item>
  <title>%[2]s</title><link>https://old.example.test/p%[1]d/</link>
  <content:encoded><![CDATA[%[3]s]]></content:encoded>
  <wp:post_id>%[1]d</wp:post_id><wp:post_date_gmt><![CDATA[2025-03-01 09:00:00]]></wp:post_date_gmt><wp:post_modified_gmt><![CDATA[2025-03-02 09:00:00]]></wp:post_modified_gmt>
  <wp:post_name><![CDATA[p%[1]d]]></wp:post_name><wp:status><![CDATA[publish]]></wp:status><wp:post_parent>0</wp:post_parent><wp:menu_order>0</wp:menu_order><wp:post_type><![CDATA[page]]></wp:post_type>
  %[4]s
 </item>
`, id, title, content, meta)
	}
	yoast := func(v string) string {
		return `<wp:postmeta><wp:meta_key><![CDATA[_yoast_wpseo_title]]></wp:meta_key><wp:meta_value><![CDATA[` + v + `]]></wp:meta_value></wp:postmeta>`
	}
	return `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:content="http://purl.org/rss/1.0/modules/content/"
 xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Titles Site</title><link>https://old.example.test</link><description>Fixture</description><language>en-US</language>
 <wp:base_site_url>https://old.example.test</wp:base_site_url>
` + page(41, "Team", "<p>Meet the team.</p>", yoast("About Our Team")) +
		page(42, "Services", "<p>What we do.</p>", yoast("Services %%sep%% %%sitename%%")) +
		page(43, "Rows", `[vc_row desktop_visibility="yes"][vc_column][vc_column_text]Mobile only text[/vc_column_text][/vc_column][/vc_row][vc_row mobile_visibility="yes"][vc_column][vc_column_text]Desktop only text[/vc_column_text][/vc_column][/vc_row]`, "") +
		`</channel>
</rss>`
}

func TestImportTitlesDeviceRows_Integration(t *testing.T) {
	e := newACFEnv(t, titlesDeviceRowsWXR())
	res := e.run().res

	if got := e.attrs("41"); got["meta_title"] != "About Our Team" || got["meta_title_exact"] != true {
		t.Errorf("page 41 title attrs = %v / %v", got["meta_title"], got["meta_title_exact"])
	}
	// "Services %%sep%% %%sitename%%" on the page "Services" is the default
	// template, but this site has another name than "Titles Site": the title
	// the old site printed is kept whole and exact (see ownTitle).
	if got := e.attrs("42"); got["meta_title"] != "Services - Titles Site" || got["meta_title_exact"] != true {
		t.Errorf("page 42 title attrs = %v / %v", got["meta_title"], got["meta_title_exact"])
	}

	body := e.body("43")
	for _, want := range []string{"hm-hide-desktop", "hm-hide-mobile", "Mobile only text", "Desktop only text"} {
		if !strings.Contains(body, want) {
			t.Errorf("page 43 body lacks %q: %q", want, body)
		}
	}
	if res.DeviceRows == nil || len(res.DeviceRows.Pages) != 1 || res.DeviceRows.Pages[0].Rows != 2 {
		t.Fatalf("device rows = %+v, want 1 page with 2 rows", res.DeviceRows)
	}
}
