package wpimport

import (
	"regexp"
	"strings"
	"sync"
)

// diviInternalType are the post types in which Divi keeps its library, its
// Theme Builder, its options and its code snippets. An export of all content
// holds them, and they are no pages: imported as content, the footer of the
// old site became a page of its own, with an address and a sitemap entry.
// "project" is not one of them: Divi shows projects to visitors.
var diviInternalType = map[string]bool{
	"et_pb_layout": true, "et_tb_item": true, "et_theme_builder": true, "et_template": true,
	"et_header_layout": true, "et_body_layout": true, "et_footer_layout": true,
	"et_theme_options": true, "et_code_snippet": true,
}

// diviThemeLayout names what a Theme Builder layout replaces on the old site.
var diviThemeLayout = map[string]string{
	"et_header_layout": "header", "et_body_layout": "page template", "et_footer_layout": "footer",
}

// diviLayoutWarning tells the owner which Theme Builder layouts (post type ->
// number) stay behind, "" when there are none.
func diviLayoutWarning(n map[string]int) string {
	var parts []string
	for _, t := range []string{"et_header_layout", "et_body_layout", "et_footer_layout"} {
		if n[t] > 0 {
			parts = append(parts, plural(n[t], diviThemeLayout[t], diviThemeLayout[t]+"s"))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Divi Theme Builder: " + strings.Join(parts, ", ") + " not imported. Copy the text you need from the old site: a header or footer can be built under Theme > Layout parts."
}

var diviRenderedLayoutRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`et_pb_(?:fullwidth_)?section_[0-9]+_tb_(header|body|footer)`)
})

// diviThemeBuilderNote is the same for a live site, read from its home page:
// Divi numbers the sections of a Theme Builder layout "et_pb_section_0_tb_footer".
// "" when the page has none.
func diviThemeBuilderNote(doc string) string {
	n := map[string]int{}
	for _, m := range diviRenderedLayoutRe().FindAllStringSubmatch(doc, -1) {
		n["et_"+m[1]+"_layout"] = 1
	}
	w := diviLayoutWarning(n)
	if n["et_header_layout"]+n["et_footer_layout"] > 0 {
		w += " An import from an export file saves it as a layout part."
	}
	return w
}
