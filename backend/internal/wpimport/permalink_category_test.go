package wpimport

import (
	"fmt"
	"strings"
	"testing"
)

// catWXR builds an export whose posts are filed under categories, linked the way
// the given structure makes WordPress link them.
func catWXR(posts [][3]string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>Cats</title><link>https://cat.example.test</link><language>en</language>
<wp:base_site_url>https://cat.example.test</wp:base_site_url>
<wp:author><wp:author_login>jess</wp:author_login><wp:author_display_name>Jess</wp:author_display_name></wp:author>
<wp:author><wp:author_login>tom</wp:author_login><wp:author_display_name>Tom</wp:author_display_name></wp:author>
<wp:category><wp:term_id>1</wp:term_id><wp:category_nicename>general</wp:category_nicename><wp:category_parent/><wp:cat_name>General</wp:cat_name></wp:category>
<wp:category><wp:term_id>2</wp:term_id><wp:category_nicename>repairs</wp:category_nicename><wp:category_parent/><wp:cat_name>Repairs</wp:cat_name></wp:category>
<wp:category><wp:term_id>3</wp:term_id><wp:category_nicename>rides</wp:category_nicename><wp:category_parent/><wp:cat_name>Rides</wp:cat_name></wp:category>
<wp:category><wp:term_id>4</wp:term_id><wp:category_nicename>gravel</wp:category_nicename><wp:category_parent>rides</wp:category_parent><wp:cat_name>Gravel</wp:cat_name></wp:category>
<wp:category><wp:term_id>5</wp:term_id><wp:category_nicename>news</wp:category_nicename><wp:category_parent/><wp:cat_name>News</wp:cat_name></wp:category>
`)
	for i, p := range posts { // path, category, author
		slug := p[0][strings.LastIndex(strings.TrimSuffix(p[0], "/"), "/")+1:]
		slug = strings.TrimSuffix(slug, "/")
		fmt.Fprintf(&b, `<item><title>Post %d</title><link>https://cat.example.test%s</link><dc:creator>%s</dc:creator><wp:post_id>%d</wp:post_id><wp:post_name>%s</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type><wp:post_date_gmt>2025-03-13 22:00:00</wp:post_date_gmt><category domain="category" nicename="%s"><![CDATA[x]]></category><content:encoded><![CDATA[<p>x</p>]]></content:encoded></item>
`, i, p[0], p[2], 20+i, slug, p[1])
	}
	b.WriteString("</channel></rss>")
	return b.String()
}

// With /%category%/%postname%/ the posts of each category share a different
// first segment. The import read the commonest as a fixed prefix
// ("/general/%postname%/") and moved every post under it, so a News post ended
// up at /general/we-moved. It now names the structure, which cannot be a
// pattern, so posts keep this site's pattern and every old address forwards.
func TestPermalinkCategoryStructureIsRecognised(t *testing.T) {
	d, err := ParseWXR(strings.NewReader(catWXR([][3]string{
		{"/general/hello-world/", "general", "jess"},
		{"/general/holiday-hours/", "general", "jess"},
		{"/repairs/replace-a-chain/", "repairs", "jess"},
		{"/repairs/tubeless-tyres/", "repairs", "tom"},
		{"/news/we-moved/", "news", "tom"},
		{"/rides/night-ride-series/", "rides", "tom"},
		{"/rides/gravel/saturday-gravel-loop/", "gravel", "tom"},
	})), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Site.Permalink != "/%category%/%postname%/" {
		t.Fatalf("permalink %q, want /%%category%%/%%postname%%/", d.Site.Permalink)
	}
	if _, ok := PatternFromPermalink(d.Site.Permalink); ok {
		t.Error("a category structure became a pattern")
	}
	if w := strings.Join(Scan(d, "test").Warnings, "\n"); !strings.Contains(w, "/%category%/%postname%/ cannot be a Hatamoto URL pattern") {
		t.Errorf("scan warnings %q, want the not-a-pattern line", w)
	}
}

// A site that files every post under one category has one prefix for all of
// them: it stays a fixed prefix, which keeps every old address as it is.
func TestPermalinkOneCategoryStaysAFixedPrefix(t *testing.T) {
	d, err := ParseWXR(strings.NewReader(catWXR([][3]string{
		{"/news/we-moved/", "news", "tom"},
		{"/news/holiday-hours/", "news", "jess"},
	})), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Site.Permalink != "/news/%postname%/" {
		t.Errorf("permalink %q, want /news/%%postname%%/", d.Site.Permalink)
	}
}

// /%author%/%postname%/ is recognised the same way.
func TestPermalinkAuthorStructureIsRecognised(t *testing.T) {
	d, err := ParseWXR(strings.NewReader(catWXR([][3]string{
		{"/jess/hello-world/", "general", "jess"},
		{"/jess/replace-a-chain/", "repairs", "jess"},
		{"/tom/we-moved/", "news", "tom"},
	})), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Site.Permalink != "/%author%/%postname%/" {
		t.Errorf("permalink %q, want /%%author%%/%%postname%%/", d.Site.Permalink)
	}
}
