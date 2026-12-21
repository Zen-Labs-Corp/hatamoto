package wpimport

import (
	"strings"
	"testing"
)

// A social title is kept only when the owner set one: never the SEO title,
// the item's own title, or the SEO title cut before its site name, which are
// the plugins' defaults.
func TestSocialTitle(t *testing.T) {
	for _, c := range []struct{ og, seo, own, want string }{
		{"Book a lawn mow this week", "Lawn Mowing Service • Garden Care", "Lawn Mowing", "Book a lawn mow this week"},
		{"Lawn Mowing Service • Garden Care", "Lawn Mowing Service • Garden Care", "Lawn Mowing", ""},
		{"Lawn Mowing", "Lawn Mowing Service • Garden Care", "Lawn Mowing", ""},
		{"About Us", "About Us • Garden Care", "About", ""},
		{"  ", "About Us • Garden Care", "About", ""},
		{"About", "About Us • Garden Care", "Who we are", "About"},
	} {
		if got := socialTitle(SEO{OGTitle: c.og, Title: c.seo}, c.own); got != c.want {
			t.Errorf("socialTitle(%q, %q, %q) = %q, want %q", c.og, c.seo, c.own, got, c.want)
		}
	}
}

// The social title and description are their own post meta in Yoast, Rank
// Math and SEOPress, with the plugins' variables.
func TestSEOFromMetaSocial(t *testing.T) {
	site := Site{Title: "S"}
	it := Item{Title: "Post"}
	for _, c := range []struct {
		meta        map[string]string
		title, desc string
	}{
		{map[string]string{"_yoast_wpseo_title": "%%title%%", "_yoast_wpseo_opengraph-title": "Share %%title%%", "_yoast_wpseo_opengraph-description": "Shared text"}, "Share Post", "Shared text"},
		{map[string]string{"rank_math_title": "%title%", "rank_math_facebook_title": "RM share", "rank_math_facebook_description": "RM text"}, "RM share", "RM text"},
		{map[string]string{"_seopress_titles_title": "X", "_seopress_social_fb_title": "SP share", "_seopress_social_fb_desc": "SP text"}, "SP share", "SP text"},
		{map[string]string{"_aioseo_title": "A"}, "", ""},
	} {
		s := seoFromMeta(c.meta, site, it)
		if s.OGTitle != c.title || s.OGDescription != c.desc {
			t.Errorf("%v: og = %q / %q, want %q / %q", c.meta, s.OGTitle, s.OGDescription, c.title, c.desc)
		}
	}
}

// The X (Twitter) title, description and image the owner set apart from the
// social ones are read from the head, from Yoast's REST data and from each
// plugin's post meta; where X shows the social values, nothing is kept.
func TestSEOReadsXValuesSetApart(t *testing.T) {
	head := func(twTitle, twDesc, twImage string) string {
		return `<head><title>Lawn Mowing • S</title>
<meta property="og:title" content="Book a lawn mow this week" />
<meta property="og:description" content="Striped lawns." />
<meta property="og:image" content="http://old.test/wp-content/uploads/og-lawns.jpg" />
<meta name="twitter:card" content="summary_large_image" />
<meta name="twitter:title" content="` + twTitle + `" />
<meta name="twitter:description" content="` + twDesc + `" />
<meta name="twitter:image" content="` + twImage + `" /></head>`
	}
	apart := ParseHead(head("Lawn mowing on the north side", "Fortnightly mowing.", "http://old.test/wp-content/uploads/tw-lawns.jpg"), "rankmath")
	if apart.XTitle != "Lawn mowing on the north side" || apart.XDescription != "Fortnightly mowing." || apart.XImage != "http://old.test/wp-content/uploads/tw-lawns.jpg" {
		t.Errorf("head set apart: %+v", apart)
	}
	same := ParseHead(head("Book a lawn mow this week", "Striped lawns.", "http://old.test/wp-content/uploads/og-lawns.jpg"), "rankmath")
	if same.XTitle+same.XDescription+same.XImage != "" {
		t.Errorf("head with the social values: %+v", same)
	}

	y := &yoastHead{Title: "Lawn Mowing • S", OGTitle: "Book a lawn mow this week", OGDescription: "Striped lawns.",
		TwitterTitle: "Lawn mowing on the north side", TwitterImage: "http://old.test/wp-content/uploads/tw-lawns.jpg"}
	y.OGImage = append(y.OGImage, struct {
		URL string `json:"url"`
	}{"http://old.test/wp-content/uploads/og-lawns.jpg"})
	if s := seoFromYoast(y); s.XTitle != "Lawn mowing on the north side" || s.XDescription != "" || s.XImage != "http://old.test/wp-content/uploads/tw-lawns.jpg" {
		t.Errorf("yoast: %+v", s)
	}

	site, it := Site{Title: "S"}, Item{Title: "Lawn Mowing"}
	for _, c := range []struct {
		meta          map[string]string
		title, image  string
		noteForSource string
	}{
		{map[string]string{"_yoast_wpseo_title": "%%title%%", "_yoast_wpseo_twitter-title": "On X: %%title%%", "_yoast_wpseo_twitter-image": "http://old.test/tw.jpg"}, "On X: Lawn Mowing", "http://old.test/tw.jpg", "yoast"},
		{map[string]string{"rank_math_title": "%title%", "rank_math_twitter_use_facebook": "off", "rank_math_twitter_title": "RM X", "rank_math_twitter_image": "http://old.test/tw.jpg"}, "RM X", "http://old.test/tw.jpg", "rankmath"},
		// "Use Data from Facebook Tab" on: Rank Math ignores its X values.
		{map[string]string{"rank_math_title": "%title%", "rank_math_twitter_use_facebook": "on", "rank_math_twitter_title": "RM X", "rank_math_twitter_image": "http://old.test/tw.jpg"}, "", "", "rankmath on"},
		{map[string]string{"_seopress_titles_title": "X", "_seopress_social_fb_img": "http://old.test/og.jpg", "_seopress_social_twitter_img": "http://old.test/og.jpg", "_seopress_social_twitter_title": "SP X"}, "SP X", "", "seopress"},
		{map[string]string{"_genesis_title": "Lawn", "_open_graph_title": "Share", "_twitter_title": "TSF X"}, "TSF X", "", "tsf"},
	} {
		s := seoFromMeta(c.meta, site, it)
		if s.XTitle != c.title || s.XImage != c.image {
			t.Errorf("%s: X title %q image %q, want %q and %q", c.noteForSource, s.XTitle, s.XImage, c.title, c.image)
		}
	}
}

// The report names the pages whose X values are not carried, under the SEO
// settings' "Not mapped", even when the settings themselves are not read.
func TestXCardNoteInSEOReport(t *testing.T) {
	d := &Dump{Items: []Item{
		{ID: "18", Type: "page", Status: wpPublish, Title: "Lawn Mowing", SEO: SEO{Title: "Lawn", XImage: "http://old.test/tw.jpg", XTitle: "On X"}},
		{ID: "19", Type: "page", Status: wpPublish, Title: "Hedges", SEO: SEO{Title: "Hedges", XImage: "http://old.test/tw2.jpg"}},
		{ID: "20", Type: "page", Status: wpPublish, Title: "About", SEO: SEO{Title: "About"}},
		{ID: "21", Type: "page", Status: wpTrash, Title: "Old", SEO: SEO{XImage: "http://old.test/tw3.jpg"}},
	}}
	r := &Runner{dump: d, opts: Options{NoSEOLive: true}, res: &Result{}}
	if err := r.importSEO(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := "X (Twitter) image and title set apart on 2 pages (Lawn Mowing, Hedges): not carried, as X shows the share image and text of each page here (its SEO panel)"
	if r.res.SEO == nil || len(r.res.SEO.NotMapped) != 1 || r.res.SEO.NotMapped[0] != want {
		t.Fatalf("SEO result = %+v, want the line %q", r.res.SEO, want)
	}
	if got := xCardNote(d.Items[2:3]); got != "" {
		t.Errorf("no X values: %q", got)
	}
}

// From an export file: a page with its own X image in Yoast is named in the
// report, a page without one is not.
func TestXCardFromWXRNamedInReport(t *testing.T) {
	const wxr = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>Social</title><link>https://old.test</link><wp:base_site_url>https://old.test</wp:base_site_url>
 <item><title>Lawn Mowing</title><link>https://old.test/lawn-mowing/</link><wp:post_id>18</wp:post_id><wp:post_name>lawn-mowing</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>
  <wp:postmeta><wp:meta_key>_yoast_wpseo_title</wp:meta_key><wp:meta_value><![CDATA[Lawn mowing]]></wp:meta_value></wp:postmeta>
  <wp:postmeta><wp:meta_key>_yoast_wpseo_opengraph-image</wp:meta_key><wp:meta_value><![CDATA[https://old.test/wp-content/uploads/og-lawns.jpg]]></wp:meta_value></wp:postmeta>
  <wp:postmeta><wp:meta_key>_yoast_wpseo_twitter-image</wp:meta_key><wp:meta_value><![CDATA[https://old.test/wp-content/uploads/tw-lawns.jpg]]></wp:meta_value></wp:postmeta>
 </item>
 <item><title>Hedges</title><link>https://old.test/hedges/</link><wp:post_id>19</wp:post_id><wp:post_name>hedges</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>
  <wp:postmeta><wp:meta_key>_yoast_wpseo_title</wp:meta_key><wp:meta_value><![CDATA[Hedges]]></wp:meta_value></wp:postmeta>
 </item>
</channel></rss>`
	d, err := ParseWXR(strings.NewReader(wxr), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{dump: d, opts: Options{NoSEOLive: true}, res: &Result{}}
	if err := r.importSEO(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r.res.SEO == nil || len(r.res.SEO.NotMapped) != 1 || !strings.HasPrefix(r.res.SEO.NotMapped[0], "X (Twitter) image set apart on 1 page (Lawn Mowing): not carried") {
		t.Fatalf("SEO result = %+v, want Lawn Mowing's X image under Not mapped", r.res.SEO)
	}
}

// Over the site's address the social description the owner set is kept: it
// differs from the page's meta description, which every SEO plugin prints
// there by default. Without a meta description it may be the excerpt, so it
// is not kept.
func TestLiveSEOKeepsOwnSocialDescription(t *testing.T) {
	head := func(meta, og string) string {
		h := `<head><title>Lawn Mowing • S</title>`
		if meta != "" {
			h += `<meta name="description" content="` + meta + `" />`
		}
		return h + `<meta property="og:description" content="` + og + `" /></head>`
	}
	for _, c := range []struct{ meta, og, want string }{
		{"Weekly or fortnightly lawn mowing.", "Striped lawns, tidy edges and no mess left behind.", "Striped lawns, tidy edges and no mess left behind."},
		{"Weekly or fortnightly lawn mowing.", "Weekly or fortnightly lawn mowing.", ""},
		{"", "Call 02 9000 0000 or email us.", ""},
		{"Tidy &amp; quick.", "Tidy & quick.", ""},
	} {
		if got := ParseHead(head(c.meta, c.og), "rankmath").OGDescription; got != c.want {
			t.Errorf("head meta %q og %q: social description %q, want %q", c.meta, c.og, got, c.want)
		}
	}
	y := seoFromYoast(&yoastHead{Title: "Lawn Mowing • S", Description: "Weekly mowing.", OGDescription: "Striped lawns &amp; tidy edges."})
	if y.OGDescription != "Striped lawns & tidy edges." {
		t.Errorf("yoast: social description %q", y.OGDescription)
	}
	if y := seoFromYoast(&yoastHead{Title: "A", OGDescription: "From the excerpt"}); y.OGDescription != "" {
		t.Errorf("yoast without a meta description: social description %q, want none", y.OGDescription)
	}
}

// A live read takes og:title from the head and from Yoast's REST data, and
// og:description only when the page has a meta description it differs from.
func TestLiveSEOReadsOGTitleOnly(t *testing.T) {
	s := ParseHead(`<head><title>A • S</title><meta property="og:title" content="Share A"><meta property="og:description" content="excerpt"></head>`, "rankmath")
	if s.OGTitle != "Share A" || s.OGDescription != "" {
		t.Errorf("head: %+v", s)
	}
	y := seoFromYoast(&yoastHead{Title: "A • S", OGTitle: "Share &amp; A"})
	if y.OGTitle != "Share & A" || y.OGDescription != "" {
		t.Errorf("yoast: %+v", y)
	}
}
