//go:build integration

package wpimport

import (
	"strings"
	"testing"
)

const galleryImportWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Workshop</title><link>https://old.example.test</link><language>en-US</language>
 <wp:base_site_url>https://old.example.test</wp:base_site_url>
 <item><title>gwx-chain</title><link>https://old.example.test/gwx-chain/</link>
  <wp:post_id>40</wp:post_id><wp:status>inherit</wp:status><wp:post_parent>0</wp:post_parent><wp:post_type>attachment</wp:post_type>
  <wp:attachment_url>https://old.example.test/wp-content/uploads/2026/12/gwx-chain.jpg</wp:attachment_url></item>
 <item><title>gwx-dog</title><link>https://old.example.test/gwx-photos/gwx-dog/</link>
  <wp:post_id>96</wp:post_id><wp:status>inherit</wp:status><wp:post_parent>93</wp:post_parent><wp:post_type>attachment</wp:post_type>
  <wp:attachment_url>https://old.example.test/wp-content/uploads/2026/12/gwx-dog.jpg</wp:attachment_url></item>
 <item><title>Workshop photos</title><link>https://old.example.test/gwx-photos/</link>
  <content:encoded><![CDATA[Snaps from the workshop floor.

[gallery]

[gallery ids="40"]]]></content:encoded>
  <wp:post_id>93</wp:post_id><wp:post_name>gwx-photos</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
</channel></rss>`

// A classic [gallery] in an export file comes across with its pictures, both
// the one with ids and the bare one that shows the page's own images. On main
// both were removed, with their pictures, and the page listed as
// "shortcodes removed: gallery".
func TestExportFileGalleryKeepsItsPictures_Integration(t *testing.T) {
	e := newACFEnv(t, galleryImportWXR)
	r := e.run()
	dog := r.mediaURL(e.ctx, e.srv.URL+"/wp-content/uploads/2026/12/gwx-dog.jpg")
	chain := r.mediaURL(e.ctx, e.srv.URL+"/wp-content/uploads/2026/12/gwx-chain.jpg")
	content, _ := e.attrs("93")["content"].(string)
	if n := strings.Count(content, `<figure class="wp-block-gallery`); n != 2 {
		t.Errorf("galleries = %d, want 2:\n%s", n, content)
	}
	for _, f := range []string{dog, chain} {
		if !strings.HasPrefix(f, "/media/") || !strings.Contains(content, `<img src="`+f+`"`) {
			t.Errorf("content lacks picture %q:\n%s", f, content)
		}
	}
	for _, n := range r.res.Report.LowFidelity {
		if strings.Contains(n.Reason, "gallery") {
			t.Errorf("page listed for its gallery: %+v", n)
		}
	}
}
