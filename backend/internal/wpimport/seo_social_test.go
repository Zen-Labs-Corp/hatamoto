package wpimport

import "testing"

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

// A live read takes og:title from the head and from Yoast's REST data, never
// og:description.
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
