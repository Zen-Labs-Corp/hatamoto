package wpimport

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
)

func TestConvertStripsBlockCommentsAndKeepsEmbeds(t *testing.T) {
	in := `<!-- wp:paragraph --><p>Hi</p><!-- /wp:paragraph -->
<!-- wp:embed {"url":"https://www.youtube.com/watch?v=dQw4w9WgXcQ"} -->
<figure class="wp-block-embed"><div class="wp-block-embed__wrapper">
https://www.youtube.com/watch?v=dQw4w9WgXcQ
</div></figure>
<!-- /wp:embed -->
<p>https://vimeo.com/76979871</p>
<figure class="wp-block-embed"><div class="wp-block-embed__wrapper"><iframe src="https://www.youtube.com/embed/abcdefghijk?feature=oembed" width="500"></iframe></div></figure>
<iframe src="https://maps.example.com/embed"></iframe>`
	c := Convert(in, false)
	if strings.Contains(c.HTML, "<!--") {
		t.Errorf("comments left: %s", c.HTML)
	}
	for _, want := range []string{"youtube.com/embed/dQw4w9WgXcQ", "player.vimeo.com/video/76979871", "youtube.com/embed/abcdefghijk"} {
		if !strings.Contains(c.HTML, want) {
			t.Errorf("missing %s in %s", want, c.HTML)
		}
	}
	if strings.Contains(c.HTML, "maps.example.com") || len(c.Dropped) != 1 {
		t.Errorf("unsupported iframe kept: %s %v", c.HTML, c.Dropped)
	}
	if c.Embeds != 3 {
		t.Errorf("embeds = %d", c.Embeds)
	}
	// The sanitiser must keep the converted embeds.
	clean := entity.SanitizeRichText(c.HTML)
	if strings.Count(clean, "<iframe") != 3 {
		t.Errorf("sanitiser dropped an embed: %s", clean)
	}
}

func TestConvertFormsShortcodesBuilders(t *testing.T) {
	in := `<p>Intro</p><div class="wpcf7"><form>x</form></div><p>[contact-form-7 id="5"]</p><p>See [sic] and [1].</p>
<p>[acme_widget a="b"]</p><div data-elementor-type="wp-page"></div>`
	c := Convert(in, false)
	if strings.Contains(c.HTML, "wpcf7") || strings.Contains(c.HTML, "contact-form-7") || strings.Contains(c.HTML, "acme_widget") {
		t.Errorf("not removed: %s", c.HTML)
	}
	if !strings.Contains(c.HTML, "[sic]") || !strings.Contains(c.HTML, "[1]") {
		t.Errorf("non-shortcode text damaged: %s", c.HTML)
	}
	if got := strings.Join(c.Shortcodes, ","); got != "acme_widget,contact-form-7" {
		t.Errorf("shortcodes = %s", got)
	}
	if strings.Join(c.Forms, ",") != "Contact Form 7" || strings.Join(c.Builders, ",") != "Elementor" {
		t.Errorf("forms %v builders %v", c.Forms, c.Builders)
	}
}

func TestConvertRawClassicContent(t *testing.T) {
	in := "First para\nsecond line\n\n[caption id=\"a\"]<img src=\"/x.png\" alt=\"\"> A caption[/caption]\n\n<h2>Head</h2>"
	c := Convert(in, true)
	for _, want := range []string{"<p>First para<br/>", "<figure><img", "<figcaption>A caption</figcaption>", "<h2>Head</h2>"} {
		if !strings.Contains(c.HTML, want) {
			t.Errorf("missing %q in %s", want, c.HTML)
		}
	}
}

func TestConvertRawClassicList(t *testing.T) {
	in := "<ul>\n<li>One</li>\n<li>Two</li>\n</ul>\n\"Quoted\" text -- with a dash"
	c := Convert(in, true)
	if !strings.Contains(c.HTML, "<li>One</li>\n<li>Two</li>") {
		t.Errorf("list items not kept apart: %s", c.HTML)
	}
	if strings.Contains(c.HTML, "<br") {
		t.Errorf("stray line break: %s", c.HTML)
	}
	if !strings.Contains(c.HTML, "<p>") || !strings.Contains(c.HTML, "Quoted") {
		t.Errorf("trailing text not in a paragraph: %s", c.HTML)
	}
}

func TestConvertRawStrongLineKeepsParagraph(t *testing.T) {
	c := Convert("<strong>Heading</strong>\n<p>Body</p>", true)
	if want := "<p><strong>Heading</strong></p>\n<p>Body</p>"; c.HTML != want {
		t.Errorf("HTML = %q, want %q", c.HTML, want)
	}
}

func TestClassicBody(t *testing.T) {
	tests := []struct {
		name, in string
		want     bool
	}{
		{"plain", "Hello\n\nworld", true},
		{"block editor", "<!-- wp:paragraph --><p>x</p><!-- /wp:paragraph -->", false},
		{"wpbakery", "[vc_row][vc_column]x[/vc_column][/vc_row]", false},
		{"divi", "[et_pb_section]x[/et_pb_section]", false},
		{"elementor", `<div data-elementor-type="wp-page">x</div>`, false},
	}
	for _, tt := range tests {
		res := Converted{Builders: DetectBuilders(tt.in)}
		if got := classicBody(tt.in, &res); got != tt.want {
			t.Errorf("%s: classicBody = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestConvertRawClassicTexturize(t *testing.T) {
	in := "\"Quoted\" text -- with a dash"
	if c := Convert(in, true); c.HTML != "<p>“Quoted” text — with a dash</p>" {
		t.Errorf("classic body: %s", c.HTML)
	}
	if c := Convert(in, true, WithSiteLanguage("en-GB")); !strings.Contains(c.HTML, "“Quoted”") {
		t.Errorf("English site: %s", c.HTML)
	}
	if c := Convert(in, true, WithSiteLanguage("de-DE")); strings.ContainsAny(c.HTML, "“”—") {
		t.Errorf("non-English site was texturized: %s", c.HTML)
	}
	if c := Convert(in, false); strings.ContainsAny(c.HTML, "“”—") {
		t.Errorf("rendered body was texturized: %s", c.HTML)
	}
	block := "<!-- wp:paragraph --><p>\"x\"</p><!-- /wp:paragraph -->"
	if c := Convert(block, true); strings.ContainsAny(c.HTML, "“”") {
		t.Errorf("block body was texturized: %s", c.HTML)
	}
}

func TestRewrite(t *testing.T) {
	id := uuid.New()
	rw := &Rewriter{
		Hosts: map[string]bool{"old.example": true},
		Media: func(u *url.URL) (string, bool) {
			if mediaKey(u) == "2024/05/a.jpg" {
				return "/media/t/a.jpg", true
			}
			return "", false
		},
		Entity: func(p string, q url.Values) (EntityRef, bool) {
			if normPath(p) == "/2024/05/hello" {
				return EntityRef{ID: id, Path: "/2024/05/hello"}, true
			}
			return EntityRef{}, false
		},
	}
	in := `<p><a href="https://old.example/2024/05/hello/#top">post</a> <a href="https://old.example/about/">about</a>
<a href="https://elsewhere.test/x">ext</a> <img src="https://old.example/wp-content/uploads/2024/05/a-300x200.jpg" srcset="x 1w">
<img src="https://old.example/wp-content/uploads/gone.png"> <a href="https://old.example/wp-content/uploads/gone.pdf">pdf</a></p>`
	out, st := rw.Rewrite(in)
	for _, want := range []string{`data-entity-id="` + id.String() + `"`, `href="/2024/05/hello#top"`, `href="/about/"`, `src="/media/t/a.jpg"`, `href="https://elsewhere.test/x"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(out, "old.example") || strings.Contains(out, "srcset") || strings.Contains(out, "wp-content") {
		t.Errorf("old URLs left: %s", out)
	}
	if st.MediaRewritten != 1 || len(st.Unresolved) != 2 || st.LinksRewritten != 2 {
		t.Errorf("stats %+v", st)
	}
	if left := WPContentURLs(out); len(left) != 0 {
		t.Errorf("WPContentURLs = %v", left)
	}
}

func TestMediaKeyStripsSizes(t *testing.T) {
	for in, want := range map[string]string{
		"https://x.test/wp-content/uploads/2024/05/a-300x200.jpg":  "2024/05/a.jpg",
		"https://x.test/wp-content/uploads/2024/05/a-scaled.jpg":   "2024/05/a.jpg",
		"https://x.test/wp-content/uploads/2024/05/a.jpg":          "2024/05/a.jpg",
		"https://x.test/wp-content/uploads/2024/05/my%20pic.png":   "2024/05/my pic.png",
		"https://x.test/wp-content/themes/t/img/logo-100x20.svg":   "wp-content/themes/t/img/logo.svg",
		"https://x.test/wp-content/uploads/2024/05/2020-12-31.jpg": "2024/05/2020-12-31.jpg",
	} {
		u, _ := url.Parse(in)
		if got := mediaKey(u); got != want {
			t.Errorf("mediaKey(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestConvertCaptionEmbedNamesConverted(t *testing.T) {
	const cap = `[caption id="a"]<img src="/x.png" alt=""> A[/caption]`
	const emb = `[embed]https://www.youtube.com/watch?v=abc[/embed]`
	for _, tc := range []struct {
		name, in string
		want     []string
	}{
		{"caption", cap, []string{"caption"}},
		{"embed", emb, []string{"embed"}},
		{"sorted with wpbakery", cap + "\n\n" + emb + "\n\n" + `[vc_custom_heading text="A"][/vc_custom_heading]`, []string{"caption", "embed", "vc_custom_heading"}},
		{"two captions once", cap + "\n\n" + cap, []string{"caption"}},
	} {
		c := Convert(tc.in, true)
		if !slices.Equal(c.ShortcodesConverted, tc.want) || len(c.Shortcodes) != 0 {
			t.Errorf("%s: converted=%v shortcodes=%v", tc.name, c.ShortcodesConverted, c.Shortcodes)
		}
	}
	c := Convert(`[embed]x`, true)
	if slices.Contains(c.ShortcodesConverted, "embed") || !slices.Contains(c.Shortcodes, "embed") {
		t.Errorf("unclosed: converted=%v shortcodes=%v", c.ShortcodesConverted, c.Shortcodes)
	}
}

// TestConvertDropsEveryCommentForm covers the comment forms the HTML parser
// accepts besides <!-- ... -->: none may survive to split a shortcode from
// its closing bracket, so a second conversion finds nothing new.
func TestConvertDropsEveryCommentForm(t *testing.T) {
	for _, c := range []string{"<!-->", "<!--->", "<!-- x --!>", "<!-- x", "<!>", "<?x>", "</ x>"} {
		in := "<p>[gallery ids=1" + c + "]</p>"
		got := Convert(in, false)
		if strings.Contains(got.HTML, "<!--") {
			t.Errorf("%q: comment left in %q", c, got.HTML)
		}
		if again := Convert(got.HTML, false); len(again.Shortcodes) > 0 {
			t.Errorf("%q: shortcode %v found on a second pass over %q", c, again.Shortcodes, got.HTML)
		}
	}
}

// TestConvertKeepsNULApart: a NUL between "[" and a shortcode name must not
// vanish in the HTML parser and leave a shortcode behind.
func TestConvertKeepsNULApart(t *testing.T) {
	for _, raw := range []bool{true, false} {
		got := Convert("[\x00et_pb_section]x", raw).HTML
		if strings.Contains(got, "[et_pb_") || strings.Contains(got, "\x00") {
			t.Errorf("raw=%v: %q", raw, got)
		}
	}
}

// TestConvertDropsBrokenTagNames: the parser lowercases names, so a "[" in a
// tag or attribute name must not come out as a Divi shortcode.
func TestConvertDropsBrokenTagNames(t *testing.T) {
	for _, in := range []string{"<p[et_pB_x>a</p[et_pB_x>", `<p x[et_pB_y="1">a</p>`} {
		got := Convert(in, true).HTML
		if strings.Contains(got, "[et_pb_") || !strings.Contains(got, "a") {
			t.Errorf("%q -> %q", in, got)
		}
	}
}

// TestConvertNoDiviOpenerFromJoinedText: removing a shortcode must not join
// its neighbours into a Divi opener.
func TestConvertNoDiviOpenerFromJoinedText(t *testing.T) {
	if got := Convert("a [e[x y]t_pb_ b", true).HTML; strings.Contains(got, "[et_pb_") {
		t.Errorf("got %q", got)
	}
}

// TestConvertNestedShortcodeLeftovers: taking one shortcode out must not
// leave another behind.
func TestConvertNestedShortcodeLeftovers(t *testing.T) {
	got := Convert("x [/gallery[/gallery]] y", false)
	if again := Convert(got.HTML, false); len(again.Shortcodes) > 0 {
		t.Errorf("%q still holds %v", got.HTML, again.Shortcodes)
	}
}
