package wpimport

import (
	"slices"
	"strings"
	"testing"
)

func TestConvertNamesBlocksDrawnOnEachVisit(t *testing.T) {
	t.Parallel()
	in := `<!-- wp:heading --><h2 class="wp-block-heading">News</h2><!-- /wp:heading -->
<!-- wp:latest-posts {"postsToShow":3,"displayPostDate":true} /-->
<!-- wp:query {"queryId":1,"query":{"perPage":3}} -->
<div class="wp-block-query"><!-- wp:post-template --><!-- wp:post-title {"isLink":true} /--><!-- /wp:post-template --></div>
<!-- /wp:query -->
<!-- wp:search {"label":"Search"} /-->
<!-- wp:tablepress/table {"id":"1"} /-->
<!-- wp:block {"ref":12} /-->
<!-- wp:spacer {"height":"20px"} /-->
<!-- wp:social-links -->
<ul class="wp-block-social-links"><!-- wp:social-link {"url":"https://www.instagram.com/studio","service":"instagram"} /-->
<!-- wp:social-link {"service":"facebook"} /--></ul>
<!-- /wp:social-links -->`
	c := Convert(in, true)
	slices.Sort(c.NotRebuilt)
	if want := []string{"latest posts", "post list", "search box", "tablepress/table block"}; !slices.Equal(c.NotRebuilt, want) {
		t.Errorf("not rebuilt %q, want %q", c.NotRebuilt, want)
	}
	if !strings.Contains(c.HTML, `<li class="wp-social-link"><a href="https://www.instagram.com/studio">Instagram</a></li>`) || strings.Contains(c.HTML, "Facebook") {
		t.Errorf("social links: %s", c.HTML)
	}
}

func TestConvertKeepsBlockEditorFootnotes(t *testing.T) {
	t.Parallel()
	in := `<!-- wp:paragraph --><p>Clay shrinks<sup data-fn="ab-1" class="fn"><a href="#ab-1" id="ab-1-link">1</a></sup></p><!-- /wp:paragraph -->
<!-- wp:footnotes /-->`
	c := Convert(in, true, WithFootnotes(`[{"id":"ab-1","content":"About <strong>ten percent<\/strong>."}]`))
	if !strings.Contains(c.HTML, `<ol class="wp-block-footnotes"><li`) || !strings.Contains(c.HTML, `About <strong>ten percent</strong>.`) || len(c.NotRebuilt) != 0 {
		t.Errorf("footnotes: %s, not rebuilt %q", c.HTML, c.NotRebuilt)
	}
	if c = Convert(in, true); !slices.Equal(c.NotRebuilt, []string{"footnotes"}) {
		t.Errorf("without the texts: not rebuilt %q", c.NotRebuilt)
	}
}

func TestConvertRemovesBareShortcodes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in, want string
		raw      bool
		codes    []string
	}{
		{`<p>[instagram-feed]</p>`, "", false, []string{"instagram-feed"}},
		{`<p>Sign in: [ultimatemember_account]</p>`, "<p>Sign in: </p>", false, []string{"ultimatemember_account"}},
		{"<!-- wp:shortcode -->\n[addtoany]\n<!-- /wp:shortcode -->", "", true, []string{"addtoany"}},
		{`<p>ngg_shortcode_1_placeholder</p>`, "<p></p>", false, []string{"ngg"}},
		{`<p>He said [sic] and left.</p>`, `<p>He said [sic] and left.</p>`, false, nil},
		{`<p>The [so-called] expert</p>`, `<p>The [so-called] expert</p>`, false, nil},
		{`<p>[applause]</p>`, `<p>[applause]</p>`, false, nil},
	} {
		got := Convert(c.in, c.raw)
		if got.HTML != c.want || !slices.Equal(got.Shortcodes, c.codes) {
			t.Errorf("%q: %q with shortcodes %q, want %q with %q", c.in, got.HTML, got.Shortcodes, c.want, c.codes)
		}
	}
}
