package wpimport

import (
	"os"
	"strings"
	"testing"
)

// testdata/block-home.html is the body of a block-editor page of a WordPress
// 7.2 test site as its WXR export holds it (a cover with centred buttons, a
// media and text block), the site address replaced.
func TestConvertAddsTheLayoutClassesWordPressRenders(t *testing.T) {
	b, err := os.ReadFile("testdata/block-home.html")
	if err != nil {
		t.Fatal(err)
	}
	got := Convert(string(b), true).HTML
	for _, want := range []string{
		`<div class="wp-block-buttons is-layout-flex is-content-justification-center">`, // the cover's centred buttons
		`<div class="wp-block-buttons is-layout-flex">`,                                 // the media and text block's, left
		`class="wp-block-cover__background has-black-background-color has-background-dim"`,
		`<div class="wp-block-media-text is-stacked-on-mobile">`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}

	for _, c := range []struct{ in, want string }{
		{`<!-- wp:group {"layout":{"type":"flex","flexWrap":"nowrap","justifyContent":"space-between"}} -->` + "\n" + `<div class="wp-block-group"><p>a</p><p>b</p></div><!-- /wp:group -->`,
			`<div class="wp-block-group is-layout-flex is-content-justification-space-between is-nowrap">`},
		{`<!-- wp:group {"tagName":"section","layout":{"type":"flex","orientation":"vertical","justifyContent":"center"}} --><section class="wp-block-group"><p>a</p></section><!-- /wp:group -->`,
			`<section class="wp-block-group is-layout-flex is-content-justification-center is-vertical">`},
		{`<!-- wp:group {"layout":{"type":"constrained"}} --><div class="wp-block-group"><p>a</p></div><!-- /wp:group -->`,
			`<div class="wp-block-group"><p>a</p></div>`},
		{`<!-- wp:buttons {"layout":{"type":"flex","justifyContent":"right","orientation":"vertical"}} --><div class="wp-block-buttons is-vertical"></div><!-- /wp:buttons -->`,
			`<div class="wp-block-buttons is-vertical is-layout-flex is-content-justification-right"></div>`},
	} {
		if got := Convert(c.in, true).HTML; !strings.Contains(got, c.want) {
			t.Errorf("%s\n got %s\nwant %s", c.in, got, c.want)
		}
	}

	// A rendered body (REST) already carries the classes and no comments.
	in := `<div class="wp-block-buttons is-content-justification-center is-layout-flex"><div class="wp-block-button"><a class="wp-block-button__link" href="/menu/">Menu</a></div></div>`
	if got := Convert(in, false).HTML; got != in {
		t.Errorf("rendered body changed:\n%s", got)
	}
}
