package wpimport

import "testing"

func TestSEOFromMetaTSF(t *testing.T) {
	t.Parallel()
	site := Site{Title: "Garden Care"}
	it := Item{Title: "Lawn Mowing"}

	s := seoFromMeta(map[string]string{
		"_genesis_title":         "Lawn Mowing Service",
		"_genesis_description":   "Weekly mowing.",
		"_genesis_canonical_uri": "https://old.example.test/services/lawn-mowing/",
		"_genesis_noindex":       "1",
		"_social_image_url":      "https://old.example.test/wp-content/uploads/og.jpg",
	}, site, it)
	want := SEO{Source: "tsf", Title: "Lawn Mowing Service", Description: "Weekly mowing.",
		Canonical: "https://old.example.test/services/lawn-mowing/", OGImage: "https://old.example.test/wp-content/uploads/og.jpg", NoIndex: true}
	if s != want {
		t.Fatalf("TSF meta = %+v, want %+v", s, want)
	}

	// TSF adds the site name unless "Remove the site title" is ticked.
	if s := seoFromMeta(map[string]string{"_genesis_title": "Garden Care and Lawn Mowing", "_tsf_title_no_blogname": "1"}, site, it); !s.TitleExact {
		t.Errorf("no_blogname title: exact = false, want true (%+v)", s)
	}
	// A title with percent signs is kept as written: TSF has no variables.
	if s := seoFromMeta(map[string]string{"_genesis_title": "Save 20% this %month%"}, site, it); s.Title != "Save 20% this %month%" {
		t.Errorf("title = %q, want it unchanged", s.Title)
	}
	if s := seoFromMeta(map[string]string{"_genesis_noindex": "0", "_tsf_title_no_blogname": "1"}, site, it); s != (SEO{}) {
		t.Errorf("no TSF values: %+v, want the zero SEO", s)
	}
	// Another plugin's values win, as before TSF was read.
	if s := seoFromMeta(map[string]string{"_yoast_wpseo_metadesc": "Yoast desc", "_genesis_description": "TSF desc"}, site, it); s.Source != "yoast" || s.Description != "Yoast desc" {
		t.Errorf("Yoast and TSF meta: %+v, want the Yoast values", s)
	}
}
