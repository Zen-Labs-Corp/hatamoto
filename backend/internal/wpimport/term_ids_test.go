package wpimport

import (
	"strings"
	"testing"
)

// The WordPress id of each term is read from both sources: plain permalinks
// name a category by it (/?cat=3), and the site forwards that address by the
// id the import records.
func TestTermsKeepTheirWordPressIDs(t *testing.T) {
	wxr := `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:wp="http://wordpress.org/export/1.2/"><channel><title>T</title><link>https://old.example</link>
<wp:category><wp:term_id>3</wp:term_id><wp:category_nicename>news</wp:category_nicename><wp:cat_name><![CDATA[News]]></wp:cat_name></wp:category>
<wp:tag><wp:term_id>5</wp:term_id><wp:tag_slug>bikes</wp:tag_slug><wp:tag_name><![CDATA[Bikes]]></wp:tag_name></wp:tag>
</channel></rss>`
	d, err := ParseWXR(strings.NewReader(wxr), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, term := range d.Terms {
		got[term.Taxonomy+":"+term.Slug] = term.ID
	}
	if got["category:news"] != "3" || got["post_tag:bikes"] != "5" {
		t.Errorf("WXR term ids = %v, want category:news 3 and post_tag:bikes 5", got)
	}

	routes := restRoutes(map[string]string{})
	routes["/wp/v2/categories"] = `[{"id":3,"slug":"news","name":"News","description":"","parent":0,"link":"https://old.example/?cat=3"}]`
	rd := newFormsSite(t, `"wp/v2"`, routes).load(t, true)
	got = map[string]string{}
	for _, term := range rd.Terms {
		got[term.Taxonomy+":"+term.Slug] = term.ID
	}
	if got["category:news"] != "3" {
		t.Errorf("REST term ids = %v, want category:news 3", got)
	}
}
