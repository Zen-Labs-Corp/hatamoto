package wpimport

import (
	"strings"
	"testing"
)

// A WordPress export lists every term of the site, including WordPress's own
// wp_theme term on a block theme and Polylang's language, term_language,
// post_translations and term_translations terms. They were imported as term
// kinds of their own, with public archive pages such as /wp_theme/twentytwentyone/
// and /language/de/, and each translation group added a warning to the report.
func TestWXRSkipsInternalTaxonomies(t *testing.T) {
	const wxr = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>T</title><link>https://t.example.test</link><wp:base_site_url>https://t.example.test</wp:base_site_url>
<wp:category><wp:term_id>2</wp:term_id><wp:category_nicename>repairs</wp:category_nicename><wp:category_parent/><wp:cat_name>Repairs</wp:cat_name></wp:category>
<wp:tag><wp:term_id>8</wp:term_id><wp:tag_slug>tyres</wp:tag_slug><wp:tag_name>tyres</wp:tag_name></wp:tag>
<wp:term><wp:term_id>15</wp:term_id><wp:term_taxonomy>wp_theme</wp:term_taxonomy><wp:term_slug>twentytwentyone</wp:term_slug><wp:term_name>twentytwentyone</wp:term_name></wp:term>
<wp:term><wp:term_id>16</wp:term_id><wp:term_taxonomy>language</wp:term_taxonomy><wp:term_slug>de</wp:term_slug><wp:term_name>Deutsch</wp:term_name></wp:term>
<wp:term><wp:term_id>17</wp:term_id><wp:term_taxonomy>term_language</wp:term_taxonomy><wp:term_slug>pll_de</wp:term_slug><wp:term_name>Deutsch</wp:term_name></wp:term>
<wp:term><wp:term_id>18</wp:term_id><wp:term_taxonomy>post_translations</wp:term_taxonomy><wp:term_slug>pll_6763a1</wp:term_slug><wp:term_name>pll_6763a1</wp:term_name></wp:term>
<wp:term><wp:term_id>19</wp:term_id><wp:term_taxonomy>term_translations</wp:term_taxonomy><wp:term_slug>pll_6763b2</wp:term_slug><wp:term_name>pll_6763b2</wp:term_name></wp:term>
<wp:term><wp:term_id>20</wp:term_id><wp:term_taxonomy>ride_region</wp:term_taxonomy><wp:term_slug>coast</wp:term_slug><wp:term_name>Coast</wp:term_name></wp:term>
</channel></rss>`
	d, err := ParseWXR(strings.NewReader(wxr), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tm := range d.Terms {
		got = append(got, tm.Taxonomy+"/"+tm.Slug)
	}
	if strings.Join(got, " ") != "category/repairs post_tag/tyres ride_region/coast" {
		t.Errorf("terms %q, want only the category, the tag and the custom taxonomy term", got)
	}
}
