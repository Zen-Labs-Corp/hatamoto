package wpimport

import (
	"strings"
	"testing"
)

// Kadence's row of buttons keeps its alignment (hAlign) and a SiteOrigin
// button its own (design.align) when they are rebuilt from an export file.
// The rows came out on the left.
func TestWXRRebuiltButtonsKeepTheirAlignment(t *testing.T) {
	d := loadStoredWidgets(t)
	media := MediaByID(d.Media)
	for slug, want := range map[string][]string{
		// a2_k2 has "hAlign":"center"; a2_k5 has no alignment.
		"wedding-cakes": {
			"<div class=\"wp-block-buttons is-content-justification-center\">\n<div class=\"wp-block-button\"><a class=\"wp-block-button__link wp-element-button\" href=\"https://old.example/contact/\">Book a tasting</a>",
			"<div class=\"wp-block-buttons\">\n<div class=\"wp-block-button\"><span class=\"wp-block-button__link wp-element-button\">Opening soon</span>",
		},
		// "Download the flyer" has "design":{"align":"center"}.
		"farm-days": {`<div class="wp-block-buttons is-content-justification-center"><div class="wp-block-button"><a class="wp-block-button__link wp-element-button" href="https://old.example/wp-content/uploads/farm-days.pdf"`},
	} {
		it := itemBySlug(d, slug)
		if it == nil {
			t.Fatalf("%s: not in the fixture", slug)
		}
		got := Convert(it.Content, true, WithMedia(media), WithPanels(it.Meta[siteOriginPanelsKey])).HTML
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: missing %s\nin %s", slug, w, got)
			}
		}
	}
	if got := buttonsHTML(`<div class="wp-block-button"></div>`, "right"); got != `<div class="wp-block-buttons is-content-justification-right"><div class="wp-block-button"></div></div>` {
		t.Errorf("right-aligned row: %s", got)
	}
}
