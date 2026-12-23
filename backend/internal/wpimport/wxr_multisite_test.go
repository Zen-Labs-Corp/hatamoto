package wpimport

import (
	"strings"
	"testing"
)

func multisiteWXR(siteURL, blogURL string) string {
	return `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Sub</title><link>` + blogURL + `</link>
 <wp:base_site_url>` + siteURL + `</wp:base_site_url><wp:base_blog_url>` + blogURL + `</wp:base_blog_url>
 <item><title>Hello</title><link>` + blogURL + `/hello/</link><wp:post_id>5</wp:post_id><wp:post_name>hello</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type>
  <content:encoded><![CDATA[<p>Hi.</p>]]></content:encoded></item>
</channel></rss>`
}

// The export of a multisite subsite names the network in wp:base_site_url and
// the subsite in wp:base_blog_url: the import is about the subsite.
func TestParseWXRMultisiteSubsiteURL(t *testing.T) {
	for _, c := range []struct{ name, site, blog, wantURL, wantNetwork string }{
		{"subsite on its own domain", "https://www.example.com", "https://sub.example.com", "https://sub.example.com", "https://www.example.com"},
		{"subsite in a folder", "https://example.com", "https://example.com/shop/", "https://example.com/shop", "https://example.com"},
		{"single site", "https://example.com", "https://example.com/", "https://example.com", ""},
		{"single site, case differs", "https://Example.com", "https://example.com", "https://Example.com", ""},
	} {
		d, err := ParseWXR(strings.NewReader(multisiteWXR(c.site, c.blog)), WXROptions{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if d.Site.URL != c.wantURL || d.Site.NetworkURL != c.wantNetwork || d.Site.Key() != c.wantURL {
			t.Errorf("%s: URL %q network %q key %q, want %q %q", c.name, d.Site.URL, d.Site.NetworkURL, d.Site.Key(), c.wantURL, c.wantNetwork)
		}
	}
}
