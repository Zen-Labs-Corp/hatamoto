package wpimport

import (
	"strings"
	"testing"
)

// The attachment items of an export file from WordPress 7.2 (trimmed): three
// photos and a PDF attached to page 93, two photos attached to nothing.
const galleryWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Workshop</title><link>http://old.example.test</link>
 <wp:base_site_url>http://old.example.test</wp:base_site_url>
 <item><title><![CDATA[gallery-chain]]></title><link>http://old.example.test/gallery-chain/</link><excerpt:encoded><![CDATA[]]></excerpt:encoded>
  <wp:post_id>40</wp:post_id><wp:status>inherit</wp:status><wp:post_parent>0</wp:post_parent><wp:menu_order>0</wp:menu_order><wp:post_type>attachment</wp:post_type>
  <wp:attachment_url>http://old.example.test/wp-content/uploads/2026/12/gallery-chain.jpg</wp:attachment_url>
  <wp:postmeta><wp:meta_key>_wp_attachment_image_alt</wp:meta_key><wp:meta_value><![CDATA[A clean chain]]></wp:meta_value></wp:postmeta></item>
 <item><title><![CDATA[gallery-tyres]]></title><link>http://old.example.test/gallery-tyres/</link><excerpt:encoded><![CDATA[]]></excerpt:encoded>
  <wp:post_id>41</wp:post_id><wp:status>inherit</wp:status><wp:post_parent>0</wp:post_parent><wp:menu_order>0</wp:menu_order><wp:post_type>attachment</wp:post_type>
  <wp:attachment_url>http://old.example.test/wp-content/uploads/2026/12/gallery-tyres.jpg</wp:attachment_url></item>
 <item><title><![CDATA[workshop-dog]]></title><link>http://old.example.test/workshop-photos/workshop-dog/</link><excerpt:encoded><![CDATA[Biscuit keeps an eye on the stands]]></excerpt:encoded>
  <wp:post_id>96</wp:post_id><wp:status>inherit</wp:status><wp:post_parent>93</wp:post_parent><wp:menu_order>0</wp:menu_order><wp:post_type>attachment</wp:post_type>
  <wp:attachment_url>http://old.example.test/wp-content/uploads/2026/12/workshop-dog.jpg</wp:attachment_url></item>
 <item><title><![CDATA[parts-wall]]></title><link>http://old.example.test/workshop-photos/parts-wall/</link><excerpt:encoded><![CDATA[]]></excerpt:encoded>
  <wp:post_id>94</wp:post_id><wp:status>inherit</wp:status><wp:post_parent>93</wp:post_parent><wp:menu_order>0</wp:menu_order><wp:post_type>attachment</wp:post_type>
  <wp:attachment_url>http://old.example.test/wp-content/uploads/2026/12/parts-wall.jpg</wp:attachment_url>
  <wp:postmeta><wp:meta_key>_wp_attachment_image_alt</wp:meta_key><wp:meta_value><![CDATA[The parts wall]]></wp:meta_value></wp:postmeta></item>
 <item><title><![CDATA[test-ride]]></title><link>http://old.example.test/workshop-photos/test-ride/</link><excerpt:encoded><![CDATA[]]></excerpt:encoded>
  <wp:post_id>95</wp:post_id><wp:status>inherit</wp:status><wp:post_parent>93</wp:post_parent><wp:menu_order>0</wp:menu_order><wp:post_type>attachment</wp:post_type>
  <wp:attachment_url>http://old.example.test/wp-content/uploads/2026/12/test-ride.jpg</wp:attachment_url></item>
 <item><title><![CDATA[price-list]]></title><link>http://old.example.test/workshop-photos/price-list/</link><excerpt:encoded><![CDATA[]]></excerpt:encoded>
  <wp:post_id>97</wp:post_id><wp:status>inherit</wp:status><wp:post_parent>93</wp:post_parent><wp:menu_order>0</wp:menu_order><wp:post_type>attachment</wp:post_type>
  <wp:attachment_url>http://old.example.test/wp-content/uploads/2026/12/price-list.pdf</wp:attachment_url></item>
 <item><title>Workshop photos</title><link>http://old.example.test/workshop-photos/</link>
  <content:encoded><![CDATA[Snaps from the workshop floor this week.
[gallery]

All photos taken by the team.

[gallery link="none" columns="2" ids="41,40,77"]

[gallery exclude="95" order="DESC"]

[gallery ids="77,78"]]]></content:encoded>
  <wp:post_id>93</wp:post_id><wp:post_name>workshop-photos</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
</channel></rss>`

func TestConvertRebuildsClassicGalleryFromExport(t *testing.T) {
	d, err := ParseWXR(strings.NewReader(galleryWXR), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Items) != 1 {
		t.Fatalf("items = %d", len(d.Items))
	}
	it := d.Items[0]
	c := Convert(it.Content, true, WithMedia(MediaByID(d.Media)), WithPost(it.ID))
	galleries := strings.Split(c.HTML, `<figure class="wp-block-gallery`)
	if len(galleries) != 4 {
		t.Fatalf("want 3 galleries, got %d:\n%s", len(galleries)-1, c.HTML)
	}
	const up = "http://old.example.test/wp-content/uploads/2026/12/"
	// [gallery]: the images attached to the page, by id; no PDF; the caption
	// shows; each picture links to its file (the attachment page goes there).
	wantInOrder(t, galleries[1], ` columns-3 is-cropped">`,
		`<a href="`+up+`parts-wall.jpg"><img src="`+up+`parts-wall.jpg" alt="The parts wall"/></a>`,
		`<img src="`+up+`test-ride.jpg" alt=""/>`,
		`<img src="`+up+`workshop-dog.jpg" alt=""/></a><figcaption class="wp-element-caption">Biscuit keeps an eye on the stands</figcaption>`)
	if strings.Contains(galleries[1], "price-list") {
		t.Errorf("a PDF is not a gallery picture:\n%s", galleries[1])
	}
	// ids in their own order, two columns, no links; 77 is not in the file.
	wantInOrder(t, galleries[2], ` columns-2 is-cropped">`, `<img src="`+up+`gallery-tyres.jpg"`, `<img src="`+up+`gallery-chain.jpg" alt="A clean chain"/>`)
	if strings.Contains(galleries[2], "<a ") {
		t.Errorf("link=none gallery has links:\n%s", galleries[2])
	}
	// exclude and order DESC.
	wantInOrder(t, galleries[3], "workshop-dog.jpg", "parts-wall.jpg")
	if strings.Contains(galleries[3], "test-ride") {
		t.Errorf("excluded picture shown:\n%s", galleries[3])
	}
	// A gallery none of whose pictures is in the file is removed and reported as before.
	if strings.Contains(c.HTML, "[gallery") || strings.Join(c.Shortcodes, ",") != "gallery" {
		t.Errorf("Shortcodes = %v, html:\n%s", c.Shortcodes, c.HTML)
	}
	if got := strings.Join(c.ShortcodesConverted, ","); got != "gallery" {
		t.Errorf("ShortcodesConverted = %q", got)
	}
	if got := strings.Join(c.GalleryMissing, ","); got != "77,78" {
		t.Errorf("GalleryMissing = %q", got)
	}
	if !strings.Contains(c.HTML, "<p>Snaps from the workshop floor this week.</p>") || strings.Contains(c.HTML, "<br>") {
		t.Errorf("text around the gallery:\n%s", c.HTML)
	}

	// The scan lists the page for the picture the file lacks, not for a removed gallery.
	rep := Scan(d, "test")
	if len(rep.LowFidelity) != 1 || !strings.Contains(rep.LowFidelity[0].Reason, "gallery pictures not in the export file, add them by hand: 77, 78") {
		t.Errorf("scan notes = %+v", rep.LowFidelity)
	}
}

func wantInOrder(t *testing.T, s string, parts ...string) {
	t.Helper()
	at := 0
	for _, p := range parts {
		i := strings.Index(s[at:], p)
		if i < 0 {
			t.Errorf("missing (or out of order) %q in:\n%s", p, s)
			return
		}
		at += i + len(p)
	}
}

// Over the site's address WordPress has already drawn the gallery: nothing changes.
func TestConvertLeavesRenderedGalleryAlone(t *testing.T) {
	in := `<p>[gallery ids="1,2"]</p>`
	if c := Convert(in, false, WithMedia(map[string]Media{"1": {ID: "1", URL: "http://x.test/a.jpg"}}), WithPost("9")); strings.Contains(c.HTML, "wp-block-gallery") {
		t.Errorf("a rendered body was rebuilt: %s", c.HTML)
	}
}

// A random order cannot be kept on a stored page: the attached pictures keep
// WordPress's default order, the same on every import.
func TestConvertGalleryRandomOrderIsStable(t *testing.T) {
	d, err := ParseWXR(strings.NewReader(galleryWXR), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		c := Convert(`[gallery orderby="rand"]`, true, WithMedia(MediaByID(d.Media)), WithPost("93"))
		wantInOrder(t, c.HTML, "parts-wall.jpg", "test-ride.jpg", "workshop-dog.jpg")
	}
}
