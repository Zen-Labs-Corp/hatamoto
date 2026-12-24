package wpimport

import (
	"strings"
	"testing"
)

func termsWXR(listed, items string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/"><channel>
<title>Bakery</title><wp:wxr_version>1.2</wp:wxr_version><wp:base_site_url>https://old.example</wp:base_site_url><wp:base_blog_url>https://old.example</wp:base_blog_url>
` + listed + items + `</channel></rss>`
}

func termsItem(id, slug, cats string) string {
	return `<item><title>` + slug + `</title><link>https://old.example/` + slug + `/</link><content:encoded><![CDATA[<p>x</p>]]></content:encoded>
<wp:post_id>` + id + `</wp:post_id><wp:post_date_gmt>2024-05-10 09:00:00</wp:post_date_gmt><wp:post_name>` + slug + `</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type>` + cats + `</item>`
}

// An export of posts alone names their categories and tags on the posts only.
func TestParseWXRReadsTermsOfItems(t *testing.T) {
	cats := `<category domain="category" nicename="cakes"><![CDATA[Cakes &amp; Pies]]></category><category domain="post_tag" nicename="rye"><![CDATA[Rye]]></category><category domain="post_format" nicename="post-format-aside"><![CDATA[Aside]]></category>`
	d, err := ParseWXR(strings.NewReader(termsWXR("", termsItem("1", "one", cats)+termsItem("2", "two", cats))), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Terms) != 2 || d.Terms[0] != (Term{Taxonomy: "category", Slug: "cakes", Name: "Cakes & Pies"}) || d.Terms[1] != (Term{Taxonomy: "post_tag", Slug: "rye", Name: "Rye"}) {
		t.Errorf("terms = %+v", d.Terms)
	}
	if !strings.Contains(strings.Join(d.Warnings, " "), "does not list 2 of its categories and tags") {
		t.Errorf("warnings = %q", d.Warnings)
	}

	listed := `<wp:category><wp:term_id>3</wp:term_id><wp:category_nicename>cakes</wp:category_nicename><wp:category_parent>sweet</wp:category_parent><wp:cat_name><![CDATA[Cakes]]></wp:cat_name></wp:category>`
	d, err = ParseWXR(strings.NewReader(termsWXR(listed, termsItem("1", "one", `<category domain="category" nicename="cakes"><![CDATA[Cakes]]></category>`))), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Terms) != 1 || d.Terms[0].ParentSlug != "sweet" || strings.Contains(strings.Join(d.Warnings, " "), "does not list") {
		t.Errorf("a full export: terms = %+v, warnings %q", d.Terms, d.Warnings)
	}
}

// A category whose slug cannot be kept carries its old address, for the redirect.
func TestParseWXRTermLinks(t *testing.T) {
	const nea = "%ce%bd%ce%b5%ce%b1"
	cats := `<category domain="category" nicename="` + nea + `"><![CDATA[Νέα]]></category><category domain="category" nicename="news"><![CDATA[News]]></category>`
	d, err := ParseWXR(strings.NewReader(termsWXR("", termsItem("1", "one", cats))), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	links := map[string]string{}
	for _, x := range d.Terms {
		links[x.Slug] = x.Link
	}
	if links[nea] != "https://old.example/category/"+nea+"/" || links["news"] != "" {
		t.Errorf("links = %q", links)
	}

	d = &Dump{Site: Site{URL: "https://old.example", Permalink: "/journal/%postname%/"}, Terms: []Term{
		{Taxonomy: "category", Slug: "news", Name: "News"}, {Taxonomy: "category", Slug: nea, Name: "Νέα", ParentSlug: "news"}, {Taxonomy: "post_tag", Slug: nea, Name: "Νέα"}}}
	setTermLinks(d)
	if a, b := d.Terms[1].Link, d.Terms[2].Link; a != "https://old.example/journal/category/news/"+nea+"/" || b != "https://old.example/journal/tag/"+nea+"/" {
		t.Errorf("under /journal/: %q and %q", a, b)
	}
}
