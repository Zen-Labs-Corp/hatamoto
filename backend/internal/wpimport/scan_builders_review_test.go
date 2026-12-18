package wpimport

import (
	"slices"
	"strings"
	"testing"
)

// Bodies as the REST API returns them for one page of each builder, cut down.
// Beaver Builder renders its layout only in the main loop, so content.rendered
// is the stripped copy it saves in post_content, without fl- classes; only the
// raw body (context=edit) still carries its block comment.
func TestScanListsBuilderPagesForReview(t *testing.T) {
	const bbStripped = `<h1>Learn to bake</h1><p>Weekend classes.</p><a href="https://example.com/contact/" target="_self">Book a class</a>`
	d := &Dump{
		Items: []Item{
			{ID: "1", Type: "page", Status: "publish", Title: "Beaver", Content: bbStripped,
				Raw: "<!-- wp:fl-builder/layout -->\n" + bbStripped + "\n<!-- /wp:fl-builder/layout -->"},
			{ID: "2", Type: "page", Status: "publish", Title: "SiteOrigin",
				Content: `<div id="pl-40" class="panel-layout"><div id="pg-40-0" class="panel-grid panel-no-style"><div id="pgc-40-0-0" class="panel-grid-cell"><div id="panel-40-0-0-0" class="so-panel widget widget_text"><p>Find the shop</p></div></div></div></div>`},
			{ID: "3", Type: "page", Status: "publish", Title: "Kadence",
				Content: `<div class="kb-row-layout-wrap kb-row-layout-id42_a alignnone"><div class="kt-row-column-wrap kt-has-2-columns"><div class="wp-block-kadence-column kadence-column42_b"><div class="kt-inside-inner-col"><h1>Cakes</h1></div></div></div></div>`},
			{ID: "4", Type: "page", Status: "publish", Title: "Spectra",
				Content: `<div class="wp-block-uagb-container uagb-block-ua5p1 alignfull uagb-is-root-container"><div class="uagb-container-inner-blocks-wrap"><h1 class="uagb-heading-text">Gift boxes</h1></div></div>`},
			{ID: "5", Type: "page", Status: "publish", Title: "GenerateBlocks",
				Content: `<section class="gb-element-ua6g01"><div class="gb-element-ua6g02"><h1 class="gb-text">Our story</h1></div></section>`},
			{ID: "8", Type: "page", Status: "publish", Title: "GenerateBlocks 1",
				Content: `<div class="gb-container gb-container-8a"><div class="gb-inside-container"><h2 class="gb-headline">Hello</h2></div></div>`},
			{ID: "6", Type: "page", Status: "publish", Title: "Core columns",
				Content: `<div class="wp-block-columns"><div class="wp-block-column"><h3 class="wp-block-heading">Bread</h3></div><div class="wp-block-column"><p>Cakes</p></div></div>`},
			{ID: "7", Type: "post", Status: "publish", Title: "Kadence heading only",
				Content: `<h2 class="kt-adv-heading7_a wp-block-kadence-advancedheading">News</h2><p>Text.</p>`,
				Raw:     `<!-- wp:kadence/advancedheading {"uniqueID":"7_a"} --><h2 class="kt-adv-heading7_a wp-block-kadence-advancedheading">News</h2><!-- /wp:kadence/advancedheading --><p>Text.</p>`},
		},
	}
	r := Scan(d, "test")
	reason := map[string]string{}
	for _, n := range r.LowFidelity {
		reason[n.ID] = n.Reason
	}
	for id, builder := range map[string]string{"1": "Beaver Builder", "2": "SiteOrigin Page Builder", "3": "Kadence Blocks", "4": "Spectra", "5": "GenerateBlocks", "8": "GenerateBlocks"} {
		want := "page builder (" + builder + "): layout is not kept, review the text"
		if !strings.Contains(reason[id], want) {
			t.Errorf("item %s: reason %q, want %q", id, reason[id], want)
		}
		if !slices.Contains(r.PageBuilders, builder) {
			t.Errorf("PageBuilders %v lacks %s", r.PageBuilders, builder)
		}
	}
	for _, id := range []string{"6", "7"} {
		if got, ok := reason[id]; ok {
			t.Errorf("item %s listed for review: %q", id, got)
		}
	}
	if f := r.Fidelity; f.High != 2 || f.Low != 6 {
		t.Errorf("Fidelity = %+v, want 2 without changes and 6 to look at", f)
	}
}
