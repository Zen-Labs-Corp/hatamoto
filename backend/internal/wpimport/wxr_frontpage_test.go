package wpimport

import (
	"strings"
	"testing"
)

func frontPageWXR(blogURL string, items ...string) string {
	b := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>Site</title><link>https://example.com</link><wp:wxr_version>1.2</wp:wxr_version>
<wp:base_site_url>https://example.com/wp</wp:base_site_url>`
	if blogURL != "" {
		b += `<wp:base_blog_url>` + blogURL + `</wp:base_blog_url>`
	}
	return b + strings.Join(items, "") + `</channel></rss>`
}

func frontPageItem(id, status, link string) string {
	return `<item><title>Page ` + id + `</title><link>` + link + `</link><content:encoded><![CDATA[<p>x</p>]]></content:encoded>
<wp:post_id>` + id + `</wp:post_id><wp:post_name>page-` + id + `</wp:post_name><wp:status>` + status + `</wp:status>
<wp:post_type>page</wp:post_type></item>`
}

// A WXR has no show_on_front option, but the front page's permalink is the
// home URL: the one published page linking there becomes the home page.
func TestParseWXRInfersFrontPage(t *testing.T) {
	cases := []struct {
		name      string
		doc       string
		wantShow  string
		wantFront int
	}{
		{"front page found", frontPageWXR("https://example.com",
			frontPageItem("7", "draft", "https://example.com/"),
			frontPageItem("8", "publish", "https://example.com/about/"),
			frontPageItem("31", "publish", "https://example.com/")), "page", 31},
		{"no page links home: posts on the front", frontPageWXR("https://example.com",
			frontPageItem("8", "publish", "https://example.com/about/")), "", 0},
		{"two pages link home: not guessed", frontPageWXR("https://example.com",
			frontPageItem("8", "publish", "https://example.com/"),
			frontPageItem("9", "publish", "https://example.com")), "", 0},
		{"home URL differs from the WordPress address", frontPageWXR("https://example.com",
			frontPageItem("5", "publish", "https://example.com/wp/"),
			frontPageItem("6", "publish", "https://example.com/")), "page", 6},
	}
	for _, c := range cases {
		d, err := ParseWXR(strings.NewReader(c.doc), WXROptions{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if d.Site.ShowOnFront != c.wantShow || d.Site.FrontPageID != c.wantFront {
			t.Errorf("%s: show_on_front %q front %d, want %q %d", c.name, d.Site.ShowOnFront, d.Site.FrontPageID, c.wantShow, c.wantFront)
		}
	}
}
