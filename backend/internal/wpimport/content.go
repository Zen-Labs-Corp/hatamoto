package wpimport

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Converted is the result of converting one body.
type Converted struct {
	HTML       string
	Shortcodes []string // names of shortcodes found (and removed)
	// ShortcodesConverted lists the WPBakery, Divi, caption and embed shortcodes converted to HTML (sorted, unique).
	ShortcodesConverted []string
	Forms               []string // form plugins whose markup or shortcode was removed
	// FormsImported counts the form shortcodes and rendered form wrappers replaced by an imported form (WithForms).
	FormsImported int
	// FormRefs lists the id-map key (as "cf7:7") of every form replaced, one per replacement.
	FormRefs []string
	Builders []string // page builders whose markers were found
	Embeds   int      // YouTube and Vimeo embeds kept
	Dropped  []string // other things removed: unsupported iframes
	// MediaLinked names the video files whose WordPress player became a link
	// (the sanitiser keeps no <video>).
	MediaLinked []string
	// ShopParts is set when WooCommerce prices, ratings or cart buttons were taken out.
	ShopParts bool

	WPBakery      int      // WPBakery shortcodes converted or unwrapped (layout only lost)
	MissingImages []string // WPBakery image ids with no media in the source (sorted)
	DeviceRows    int      // rows kept but shown on one device only (hm-hide-desktop / hm-hide-mobile)

	Divi        int      // Divi shortcodes converted or unwrapped
	DiviUnknown []string // Divi modules kept as text only (sorted, unique)

	// Rebuilt names the builder parts of a raw body rebuilt from their saved
	// settings ("Kadence button"), one entry each; NotRebuilt names those the
	// settings could not rebuild, which are missing ("SiteOrigin Google map widget").
	Rebuilt    []string
	NotRebuilt []string
	// GalleryMissing lists the ids of [gallery] pictures the export file does
	// not hold, so the rebuilt gallery lacks them.
	GalleryMissing []string
}

var (
	blankLinesRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`\n\s*\n(?:\s*\n)*`) })
	// commentRe matches every comment the HTML parser makes: the abrupt
	// <!--> and <!--->, one closed by --> or --!>, and an unclosed one,
	// which runs to the end of the body. A form the regexp misses would come
	// back from the parser as <!---->, and text split by it would hide a
	// shortcode until the stored HTML is converted again.
	commentRe  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?s)<!--(?:-?>|.*?--!?>|.*\z)`) })
	captionRe  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?s)\[caption[^\]]*\](.*?)\[/caption\]`) })
	captionImg = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?s)^\s*(<a[^>]*>\s*<img[^>]*>\s*</a>|<img[^>]*>)\s*(.*?)\s*$`)
	})
	embedSCRe   = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?s)\[embed[^\]]*\](.*?)\[/embed\]`) })
	shortcodeRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`\[(/?)([a-zA-Z][a-zA-Z0-9_-]{1,40})((?:\s[^\[\]]*)?)\]`)
	})
	youtubeRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`^https?://(?:www\.|m\.)?(?:youtube\.com/(?:watch\?(?:[^#\s]*&)?v=|embed/|shorts/)|youtu\.be/|youtube-nocookie\.com/embed/)([A-Za-z0-9_-]{6,20})`)
	})
	vimeoRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`^https?://(?:www\.)?(?:player\.)?vimeo\.com/(?:video/)?(\d{5,12})`)
	})
	blockStart = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)^<(p|div|h[1-6]|ul|ol|li|table|blockquote|pre|figure|section|article|hr|iframe|form|aside|nav|header|footer|details|dl)[\s>/]`)
	})
	// knownShortcodes are removed even without attributes (a bare "[gallery]").
	knownShortcodes = map[string]bool{"gallery": true, "caption": true, "embed": true, "audio": true, "video": true, "playlist": true, "wpforms": true}
)

// elConClassRe finds an Elementor container class ("e-con", "e-con-boxed",
// "e-con-full", "e-parent") as a token of a class attribute: prose such as
// "an e-consultation" or "single-parent families" is not an Elementor container.
var elConClassRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`class=["'](?:[^"']*\s)?(?:e-con(?:-boxed|-full)?|e-parent)(?:\s|["'])`)
})

// builderMarkers maps a page builder to substrings of its markup or shortcodes.
var builderMarkers = []struct {
	Name    string
	Markers []string
}{
	{"Elementor", []string{"data-elementor-type", `class="elementor`, "elementor-section", "elementor-widget", "_elementor_data", "elementor-element"}},
	{"Divi", []string{"et_pb_", "et-boc", "et_builder", "<!-- wp:divi/"}},
	{"WPBakery", []string{"vc_row", "wpb_wrapper", "vc_column", "[vc_"}},
	{"Avada", []string{"fusion-builder", "fusion_builder", "[fusion_"}},
	{"Beaver Builder", []string{"fl-builder", "fl-row"}},
	{"Bricks", []string{"brxe-"}},
	// Layout blocks only: their columns, grids and button styles live in CSS the
	// import does not carry, while a lone heading or text block of the same plugin
	// comes across whole.
	{"SiteOrigin Page Builder", []string{"panel-grid-cell", "so-panel"}},
	{"Kadence Blocks", []string{"wp:kadence/rowlayout", "kb-row-layout-wrap", "wp-block-kadence-column"}},
	{"Spectra", []string{"wp-block-uagb-container", "wp-block-uagb-columns"}},
	{"GenerateBlocks", []string{"wp:generateblocks/element", "wp:generateblocks/container", "wp:generateblocks/grid"}},
}

// gbClassRe finds a GenerateBlocks layout class as a token of a class
// attribute: Spectra's "uagb-container" holds "gb-container" as a substring.
var gbClassRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`class=["'](?:[^"']*\s)?gb-(?:container|grid-wrapper|element-[A-Za-z0-9_-]+)(?:\s|["'])`)
})

// formMarkers maps a form plugin to markup left in rendered content or to a shortcode name.
var formMarkers = []struct {
	Name      string
	Markers   []string
	Shortcode string
}{
	{"Contact Form 7", []string{"wpcf7"}, "contact-form-7"},
	{"Gravity Forms", []string{"gform_wrapper"}, "gravityform"},
	{"Gravity Forms", nil, "gravityforms"},
	{"WPForms", []string{"wpforms-container", "wpforms-form"}, "wpforms"},
	{"Ninja Forms", []string{"nf-form-cont"}, "ninja_form"},
	{"Formidable", []string{"frm_forms"}, "formidable"},
	{"Fluent Forms", []string{"fluentform_wrapper", "frm-fluent-form"}, "fluentform"},
	// Forminator prints a link to its form editor next to the form for an
	// administrator, which an import over REST with an application password is.
	{"Forminator", []string{"forminator-custom-form", "forminator-edit-module"}, "forminator_form"},
	{"Everest Forms", []string{"everest-forms", "evf-container"}, "everest_form"},
	{"MetForm", []string{"elementor-widget-metform", "mf-form-wrapper"}, "metform"},
	{"Kadence Blocks", []string{"wp-block-kadence-form", "wp-block-kadence-advanced-form"}, ""},
	{"Spectra", []string{"wp-block-uagb-forms"}, ""},
	{"MC4WP", []string{"mc4wp-form"}, "mc4wp_form"},
}

// otherFormPlugin names the plugin of a form no marker matches in a report.
const otherFormPlugin = "another form plugin"

// keptFormClass marks forms that other steps import (Elementor Pro and Divi
// forms, read from their builder layouts) or that are no visitor form (the
// password form of a protected post): the converter leaves them alone.
var keptFormClass = []string{"elementor-form", "et_pb_contact_form", "post-password-form"}

// keptFieldPrefix marks the same Elementor Pro and Divi forms by the names of
// their fields, which stay when the Elementor classes are stripped first.
var keptFieldPrefix = []string{"form_fields[", "et_pb_contact_"}

// DetectBuilders returns the page builders whose markers occur in s.
func DetectBuilders(s string) []string {
	var out []string
	for _, b := range builderMarkers {
		found := b.Name == "Elementor" && elConClassRe().MatchString(s) || b.Name == "GenerateBlocks" && gbClassRe().MatchString(s)
		for _, m := range b.Markers {
			found = found || strings.Contains(s, m)
		}
		if found {
			out = append(out, b.Name)
		}
	}
	return out
}

// Convert turns a WordPress body into HTML the rich-text sanitiser keeps
// whole: block comments go, YouTube and Vimeo embeds become iframes (also from
// a bare URL), forms and shortcodes are removed and reported, responsive image
// attributes are dropped. raw is true for WXR bodies, which are stored as
// typed (shortcodes unexpanded, paragraphs not yet wrapped).
func Convert(in string, raw bool, opts ...ConvertOption) Converted {
	var o convertOpts
	for _, f := range opts {
		f(&o)
	}
	o.raw = raw
	// The HTML parser drops a NUL from text, which would join the pieces
	// around it ("[\x00et_pb_" into a Divi shortcode) after every shortcode
	// pass has run. Show it the way texturize and wpautop do.
	in = strings.ReplaceAll(in, "\x00", "\uFFFD")
	orig := in
	var res Converted
	res.Builders = DetectBuilders(in)
	if hasDivi5(in) {
		in, raw = divi5Shortcodes(in), true // before the comments go: they hold the text
		o.raw = true
	}
	if slices.Contains(res.Builders, "Elementor") {
		in = elementorUnwrap(in)
	}
	if raw {
		shortcodeBlocks(in, &o)
		in, res.Rebuilt, res.NotRebuilt = storedWidgets(in, &o)
		in = blockLayoutClasses(in)
	}
	s := commentRe().ReplaceAllString(formBlocksToShortcodes(inlineColours(in)), "")
	shortcodes := map[string]bool{}
	if strings.Contains(s, "[vc_") {
		s = wpbakery(s, &o, &res, shortcodes)
	}
	if strings.Contains(s, "[et_pb_") {
		s = divi(s, &o, &res, shortcodes)
	}
	if embedSCRe().MatchString(s) {
		res.ShortcodesConverted = append(res.ShortcodesConverted, "embed")
	}
	s = embedSCRe().ReplaceAllString(s, "<p>$1</p>")
	caption := false
	s = captionRe().ReplaceAllStringFunc(s, func(m string) string {
		caption = true
		inner := captionRe().FindStringSubmatch(m)[1]
		if p := captionImg().FindStringSubmatch(inner); p != nil {
			cap := ""
			if strings.TrimSpace(p[2]) != "" {
				cap = "<figcaption>" + p[2] + "</figcaption>"
			}
			return "<figure>" + p[1] + cap + "</figure>"
		}
		return "<figure>" + inner + "</figure>"
	})
	if caption {
		res.ShortcodesConverted = append(res.ShortcodesConverted, "caption")
	}
	if raw && strings.Contains(s, "[gallery") {
		s = galleries(s, &o, &res)
	}
	if raw && mediaSCRe().MatchString(s) {
		s = mediaShortcodes(s, &o, &res)
	}
	slices.Sort(res.ShortcodesConverted)
	res.ShortcodesConverted = slices.Compact(res.ShortcodesConverted)
	if raw {
		if classicBody(orig, &res) {
			if o.texturizeOK() {
				s = texturize(s) // WordPress order: texturize, then autop
			}
			s = wpautop(s)
		} else {
			s = autop(s)
		}
	}
	nodes, err := xhtml.ParseFragment(strings.NewReader(s), &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Body, Data: "body"})
	if err != nil {
		res.HTML = s
		return res
	}
	root := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Body, Data: "body"}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	dropComments(root)
	res.ShopParts = dropShopParts(root, false)
	latestDates(root)
	cv := &converter{res: &res, shortcodes: shortcodes, forms: map[string]bool{}, opts: &o}
	cv.walk(root)
	cv.finish()
	keepAnchors(root)
	var b strings.Builder
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		_ = xhtml.Render(&b, c)
	}
	res.HTML = strings.TrimSpace(b.String())
	if !strings.Contains(res.HTML, "<pre") { // blank lines inside preformatted text are content
		res.HTML = blankLinesRe().ReplaceAllString(res.HTML, "\n")
	}
	return res
}

// dropComments removes the comments the parser made from markup commentRe
// does not match ("<!>", "<?x>", "</ x>") and joins the text on both sides,
// so a shortcode split by one is seen whole by the walk.
func dropComments(n *xhtml.Node) {
	for ch := n.FirstChild; ch != nil; {
		next := ch.NextSibling
		switch ch.Type {
		case xhtml.CommentNode:
			n.RemoveChild(ch)
		case xhtml.TextNode:
			for next != nil && (next.Type == xhtml.TextNode || next.Type == xhtml.CommentNode) {
				if next.Type == xhtml.TextNode {
					ch.Data += next.Data
				}
				after := next.NextSibling
				n.RemoveChild(next)
				next = after
			}
		default:
			dropComments(ch)
		}
		ch = next
	}
}

type converter struct {
	res        *Converted
	shortcodes map[string]bool
	forms      map[string]bool
	drop       []*xhtml.Node
	replace    map[*xhtml.Node]*xhtml.Node
	opts       *convertOpts
}

func (c *converter) finish() {
	for n, with := range c.replace {
		if n.Parent != nil {
			n.Parent.InsertBefore(with, n)
			n.Parent.RemoveChild(n)
		}
	}
	for _, n := range c.drop {
		if n.Parent != nil {
			n.Parent.RemoveChild(n)
		}
	}
	for k := range c.shortcodes {
		c.res.Shortcodes = append(c.res.Shortcodes, k)
	}
	for k := range c.forms {
		c.res.Forms = append(c.res.Forms, k)
	}
	sort.Strings(c.res.Shortcodes)
	sort.Strings(c.res.Forms)
}

// imgAlignClass turns the old align="left|right|center" of an image into the
// alignleft, alignright or aligncenter class WordPress themes style. The site
// keeps no align attribute, so without the class an image floated in classic
// content would stand inline.
func imgAlignClass(n *xhtml.Node) {
	v := strings.ToLower(strings.TrimSpace(attr(n, "align")))
	delAttr(n, "align")
	if v != "left" && v != "right" && v != "center" { // top, middle, ...: vertical only
		return
	}
	if cls := "align" + v; !hasClassToken(n, cls) {
		setAttr(n, "class", strings.TrimSpace(attr(n, "class")+" "+cls))
	}
}

func attr(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func setAttr(n *xhtml.Node, key, val string) {
	for i, a := range n.Attr {
		if a.Key == key {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, xhtml.Attribute{Key: key, Val: val})
}

func delAttr(n *xhtml.Node, keys ...string) {
	out := n.Attr[:0]
	for _, a := range n.Attr {
		drop := false
		for _, k := range keys {
			if a.Key == k {
				drop = true
			}
		}
		if !drop {
			out = append(out, a)
		}
	}
	n.Attr = out
}

func hasClass(n *xhtml.Node, sub string) bool { return strings.Contains(attr(n, "class"), sub) }

// deviceClasses maps the class tokens a theme puts on a row hidden on one device
// (Uncode: desktop-hidden, mobile-hidden) to the core hm-hide-* classes the
// element does not carry yet. Tokens match whole, not as substrings.
func deviceClasses(class string) string {
	var add []string
	have := map[string]bool{}
	for _, tok := range strings.Fields(class) {
		have[tok] = true
	}
	for _, m := range [...]struct{ from, to string }{{"desktop-hidden", "hm-hide-desktop"}, {"mobile-hidden", "hm-hide-mobile"}} {
		if have[m.from] && !have[m.to] {
			add = append(add, m.to)
		}
	}
	return strings.Join(add, " ")
}

// isRow reports whether a class list is that of an Uncode row (vc_row, or the
// row-container section around it).
func isRow(class string) bool {
	for _, tok := range strings.Fields(class) {
		if tok == "vc_row" || tok == "row-container" {
			return true
		}
	}
	return false
}

func (c *converter) walk(n *xhtml.Node) {
	for ch := n.FirstChild; ch != nil; {
		next := ch.NextSibling
		c.visit(ch)
		ch = next
	}
}

// badName handles the names the parser builds from broken markup such as
// "<p[x": a "[" is never part of a real tag or attribute name, and the parser
// lowercases names, so "<p[et_pB_" would come out holding a Divi shortcode.
// Such attributes are dropped; such an element is replaced by its content.
func (c *converter) badName(n *xhtml.Node) bool {
	n.Attr = slices.DeleteFunc(n.Attr, func(a xhtml.Attribute) bool { return strings.ContainsRune(a.Key, '[') })
	if !strings.ContainsRune(n.Data, '[') {
		return false
	}
	c.walk(n)
	for ch := n.FirstChild; ch != nil; {
		next := ch.NextSibling
		n.RemoveChild(ch)
		n.Parent.InsertBefore(ch, n)
		ch = next
	}
	n.Parent.RemoveChild(n)
	return true
}

func (c *converter) visit(n *xhtml.Node) {
	switch n.Type {
	case xhtml.TextNode:
		c.text(n)
		return
	case xhtml.ElementNode:
	default:
		return
	}
	if c.badName(n) {
		return
	}
	if c.form(n) {
		return
	}
	alignClassFromStyle(n)
	if cls := deviceClasses(attr(n, "class")); cls != "" {
		setAttr(n, "class", attr(n, "class")+" "+cls)
		if isRow(attr(n, "class")) {
			c.res.DeviceRows++
		}
	}
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Noscript:
		c.drop = append(c.drop, n)
		return
	case atom.Iframe:
		c.iframe(n)
		return
	case atom.Embed, atom.Object:
		// A player or map in an <embed> or <object> (Spectra draws its Google map
		// so): the page text never keeps one, so it went without a word. It is
		// removed and reported like any other embed; a YouTube or Vimeo address
		// becomes the player the sanitiser keeps.
		c.embedTag(n)
		return
	case atom.Audio:
		c.audio(n)
		return
	case atom.Video:
		if c.video(n) {
			return
		}
	case atom.Img:
		imgAlignClass(n)
		delAttr(n, "srcset", "sizes", "data-srcset", "data-sizes", "decoding", "fetchpriority")
		if attr(n, "src") == "" || strings.HasPrefix(attr(n, "src"), "data:") {
			if v := attr(n, "data-src"); v != "" {
				setAttr(n, "src", v)
			}
		}
		delAttr(n, "data-src", "data-lazy-src", "data-lazy-srcset")
		if src := strings.TrimSpace(attr(n, "src")); src == "" || strings.HasPrefix(strings.ToLower(src), "data:") {
			// Nothing to show once the inline data is gone, such as the pixel
			// WPForms puts after its form block: <img class="wpforms-pix-trigger">.
			c.drop = append(c.drop, n)
		}
		return
	case atom.Figure:
		if hasClass(n, "wp-block-embed") && c.embedWrapper(n) {
			return
		}
	case atom.P, atom.Div:
		if n.DataAtom == atom.P && (c.res.WPBakery > 0 || c.res.Divi > 0) && emptyParagraph(n) {
			c.drop = append(c.drop, n) // what a converted shortcode left behind
			return
		}
		if id := attr(n, "data-divi-form"); n.DataAtom == atom.Div && id != "" && c.diviNonce(n) && c.diviForm(n, id) {
			return
		}
		if c.bareEmbed(n) {
			return
		}
		if n.DataAtom == atom.Div && hasClass(n, "wp-playlist") {
			c.playlist(n)
			return
		}
	}
	c.walk(n)
}

// emptyParagraph reports a <p> holding nothing but whitespace and line breaks.
func emptyParagraph(n *xhtml.Node) bool {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		switch {
		case ch.Type == xhtml.TextNode && strings.TrimSpace(ch.Data) == "":
		case ch.Type == xhtml.ElementNode && ch.DataAtom == atom.Br:
		default:
			return false
		}
	}
	return true
}

// formSlug is the slug of the imported form ref names, "" when it was not
// imported. Contact Form 7 forms are also found under their bare id or hash,
// the key older imports used.
func (c *converter) formSlug(ref formRef) string {
	if slug, ok := c.opts.forms[ref.Key()]; ok {
		return slug
	}
	if ref.Plugin == PluginCF7 {
		return c.opts.forms[ref.ID]
	}
	return ""
}

// replaceForm swaps a replaced form's markup or shortcode for the form shortcode.
func (c *converter) replaceForm(ref formRef, slug string) string {
	c.res.FormsImported++
	c.res.FormRefs = append(c.res.FormRefs, ref.Key())
	return `[form slug="` + slug + `"]`
}

// wrapperRef finds the form a rendered wrapper stands for: its own id, or the
// id of the first element inside it that names a form.
func wrapperRef(n *xhtml.Node) (formRef, bool) {
	if ref, ok := wrapperFormRef(attr(n, "id")); ok {
		return ref, true
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type != xhtml.ElementNode {
			continue
		}
		if ref, ok := wrapperRef(ch); ok {
			return ref, true
		}
	}
	return formRef{}, false
}

// form replaces the markup of an imported form with its shortcode and removes
// the markup of any other form plugin.
func (c *converter) form(n *xhtml.Node) bool {
	cls := attr(n, "class")
	if cls == "" && n.DataAtom != atom.Form {
		return false
	}
	for _, f := range formMarkers {
		for _, m := range f.Markers {
			if strings.Contains(cls, m) {
				if ref, ok := wrapperRef(n); ok {
					if slug := c.formSlug(ref); slug != "" {
						if c.replace == nil {
							c.replace = map[*xhtml.Node]*xhtml.Node{}
						}
						para := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.P, Data: "p"}
						para.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: c.replaceForm(ref, slug)})
						c.replace[n] = para
						return true
					}
				}
				c.forms[f.Name] = true
				c.drop = append(c.drop, n)
				return true
			}
		}
	}
	if n.DataAtom == atom.Form && visitorForm(n) {
		// A form of a plugin the import does not know: its controls would be
		// stripped and its labels left behind as loose text, with no word in
		// the report.
		c.forms[otherFormPlugin] = true
		c.drop = append(c.drop, n)
		return true
	}
	return false
}

// visitorForm reports whether a <form> asks a visitor for answers: it holds a
// text area, a list or an input other than a search box, a hidden value or a
// button. Search forms and the forms in keptFormClass are not.
func visitorForm(n *xhtml.Node) bool {
	if strings.EqualFold(attr(n, "role"), "search") {
		return false
	}
	for _, k := range keptFormClass {
		if hasClass(n, k) {
			return false
		}
	}
	fields, kept := 0, false
	var walk func(*xhtml.Node)
	walk = func(x *xhtml.Node) {
		for ch := x.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type != xhtml.ElementNode {
				continue
			}
			for _, p := range keptFieldPrefix {
				kept = kept || strings.HasPrefix(attr(ch, "name"), p)
			}
			switch ch.DataAtom {
			case atom.Textarea, atom.Select:
				fields++
			case atom.Input:
				switch strings.ToLower(attr(ch, "type")) {
				case "hidden", "submit", "button", "image", "reset", "search":
				default:
					if attr(ch, "name") != "s" {
						fields++
					}
				}
			}
			walk(ch)
		}
	}
	walk(n)
	return fields > 0 && !kept
}

// text removes shortcodes from a text node and reports them. It runs until
// nothing more comes out, since taking one out can close another
// ("[/a[/a]]" leaves "[/a]"). The [form] shortcodes it writes stand as
// NUL-delimited markers until then (Convert has turned every NUL of the body
// into U+FFFD), so a later pass does not take them out again.
func (c *converter) text(n *xhtml.Node) {
	s := n.Data
	if strings.Contains(s, "ngg_shortcode_") {
		if out := nggPlaceholderRe().ReplaceAllString(s, ""); out != s {
			c.shortcodes["ngg"] = true
			s, n.Data = out, out
			if strings.TrimSpace(out) == "" {
				c.drop = append(c.drop, n)
				return
			}
		}
	}
	if !strings.Contains(s, "[") {
		return
	}
	var forms []string
	out, changed := s, false
	for {
		next, did := c.stripShortcodes(out, &forms)
		if !did {
			break
		}
		out, changed = next, true
	}
	if !changed {
		return
	}
	for i, f := range forms {
		out = strings.Replace(out, formMarker(i), f, 1)
	}
	// Taking a shortcode out joins the text around it: "[e[x y]t_pb_" would
	// become a Divi opener after the Divi pass has run. Defuse it the way
	// that pass defuses a stray one.
	out = strings.ReplaceAll(out, "[et_pb_", "(et_pb_")
	n.Data = out
	if strings.TrimSpace(out) == "" {
		if p := n.Parent; p != nil && p.DataAtom == atom.P && p.FirstChild == n && p.LastChild == n {
			c.drop = append(c.drop, p)
		} else {
			c.drop = append(c.drop, n)
		}
	}
}

func formMarker(i int) string { return "\x00form" + strconv.Itoa(i) + "\x00" }

// stripShortcodes is one pass of text: each shortcode in s is removed, or
// for a known form replaced by a marker whose [form] is appended to forms.
func (c *converter) stripShortcodes(s string, forms *[]string) (string, bool) {
	closing := map[string]bool{}
	for _, m := range shortcodeRe().FindAllStringSubmatch(s, -1) {
		if m[1] == "/" {
			closing[m[2]] = true
		}
	}
	changed := false
	out := shortcodeRe().ReplaceAllStringFunc(s, func(m string) string {
		p := shortcodeRe().FindStringSubmatch(m)
		name, attrs := p[2], strings.TrimSpace(p[3])
		if p[1] != "/" && attrs == "" && !closing[name] && !knownShortcodes[name] && !c.opts.bare[name] &&
			!strings.Contains(name, "_") && !(strings.Contains(name, "-") && strings.TrimSpace(s) == m) {
			return m // "[sic]", "[1]", "the [so-called] expert": not a shortcode
		}
		changed = true
		if ref, ok := shortcodeFormRef(name, attrs); ok && p[1] != "/" {
			if slug := c.formSlug(ref); slug != "" {
				*forms = append(*forms, c.replaceForm(ref, slug))
				return formMarker(len(*forms) - 1)
			}
		}
		c.shortcodes[name] = true
		for _, f := range formMarkers {
			if f.Shortcode == name {
				c.forms[f.Name] = true
			}
		}
		return ""
	})
	return out, changed
}

// cf7ShortcodeID reads the form id or hash out of the attributes of a
// [contact-form-7] shortcode: id="123", id=123, or the old bare form
// [contact-form-7 123 "Title"].
func cf7ShortcodeID(attrs string) string {
	for _, p := range attrPairRe().FindAllStringSubmatch(attrs, -1) {
		if strings.EqualFold(p[1], "id") {
			return p[2] + p[3]
		}
	}
	for _, tok := range cf7Tokens(attrs) {
		if !tok.quoted {
			if v, ok := strings.CutPrefix(tok.text, "id="); ok {
				return strings.Trim(v, `"'`)
			}
			if _, err := strconv.Atoi(tok.text); err == nil {
				return tok.text
			}
		}
	}
	return ""
}

// iframe keeps YouTube and Vimeo players in the form the sanitiser allows and
// removes any other embed.
func (c *converter) iframe(n *xhtml.Node) {
	src := attr(n, "src")
	if src == "" {
		src = attr(n, "data-src")
	}
	if e := embedIframe(src); e != nil {
		n.Attr = e.Attr
		c.res.Embeds++
		c.responsiveEmbed(n)
		return
	}
	c.res.Dropped = append(c.res.Dropped, "iframe "+src)
	c.drop = append(c.drop, n)
}

// embedTag handles an <embed> or <object>: a YouTube or Vimeo address becomes
// the iframe player, anything else is removed and named in Dropped.
func (c *converter) embedTag(n *xhtml.Node) {
	src := strings.TrimSpace(firstNonEmpty(attr(n, "src"), attr(n, "data")))
	if e := embedIframe(src); e != nil {
		c.replaceWithEmbed(n, e)
		return
	}
	if src == "" {
		src = "(no address)"
	}
	c.res.Dropped = append(c.res.Dropped, n.Data+" "+src)
	c.drop = append(c.drop, n)
}

// embedWrapper converts a figure.wp-block-embed whose player was not rendered
// (only the URL is there); a rendered iframe is normalised by the walk.
func (c *converter) embedWrapper(fig *xhtml.Node) bool {
	if findAtom(fig, atom.Iframe) != nil {
		return false
	}
	u := strings.TrimSpace(textOf(fig))
	if e := embedIframe(u); e != nil {
		c.replaceWithEmbed(fig, e)
		return true
	}
	return false
}

// bareEmbed converts a paragraph or div that holds nothing but a video URL
// (alone or as a link to itself).
func (c *converter) bareEmbed(n *xhtml.Node) bool {
	if findAtom(n, atom.Iframe) != nil {
		return false
	}
	u := strings.TrimSpace(textOf(n))
	if u == "" || strings.ContainsAny(u, " \n\t") {
		return false
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == xhtml.ElementNode && ch.DataAtom != atom.A {
			return false
		}
	}
	if e := embedIframe(u); e != nil {
		c.replaceWithEmbed(n, e)
		return true
	}
	return false
}

func (c *converter) replaceWithEmbed(old, iframe *xhtml.Node) {
	fig := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Figure, Data: "figure", Attr: []xhtml.Attribute{{Key: "class", Val: "wp-block-embed is-type-video"}}}
	wrap := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div", Attr: []xhtml.Attribute{{Key: "class", Val: "wp-block-embed__wrapper"}}}
	wrap.AppendChild(iframe)
	fig.AppendChild(wrap)
	if c.replace == nil {
		c.replace = map[*xhtml.Node]*xhtml.Node{}
	}
	c.replace[old] = fig
	c.res.Embeds++
}

// embedIframe returns an <iframe> node for a YouTube or Vimeo URL (watch page
// or player), nil for anything else.
func embedIframe(u string) *xhtml.Node {
	u = html.UnescapeString(strings.TrimSpace(u))
	var src, title string
	switch {
	case youtubeRe().MatchString(u):
		src, title = "https://www.youtube.com/embed/"+youtubeRe().FindStringSubmatch(u)[1], "YouTube video"
	case vimeoRe().MatchString(u):
		src, title = "https://player.vimeo.com/video/"+vimeoRe().FindStringSubmatch(u)[1], "Vimeo video"
		if pu, err := url.Parse(u); err == nil && pu.Query().Get("h") != "" { // private video hash
			src += "?h=" + url.QueryEscape(pu.Query().Get("h"))
		}
	default:
		return nil
	}
	return &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Iframe, Data: "iframe", Attr: []xhtml.Attribute{
		{Key: "src", Val: src}, {Key: "width", Val: "560"}, {Key: "height", Val: "315"},
		{Key: "frameborder", Val: "0"}, {Key: "allowfullscreen", Val: ""}, {Key: "loading", Val: "lazy"}, {Key: "title", Val: title},
	}}
}

func findAtom(n *xhtml.Node, a atom.Atom) *xhtml.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.DataAtom == a {
			return c
		}
		if f := findAtom(c, a); f != nil {
			return f
		}
	}
	return nil
}

func textOf(n *xhtml.Node) string {
	var b strings.Builder
	var rec func(*xhtml.Node)
	rec = func(n *xhtml.Node) {
		if n.Type == xhtml.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(n)
	return b.String()
}

// autop is a small wpautop: blank-line separated chunks that are not block
// elements become paragraphs, single newlines inside them line breaks.
func autop(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if !strings.Contains(s, "\n\n") && blockStart().MatchString(strings.TrimSpace(s)) {
		return s
	}
	var out []string
	for _, chunk := range regexp.MustCompile(`\n\s*\n`).Split(s, -1) {
		chunk = strings.TrimSpace(chunk)
		if chunk == "" {
			continue
		}
		if blockStart().MatchString(chunk) {
			out = append(out, chunk)
			continue
		}
		out = append(out, "<p>"+strings.ReplaceAll(chunk, "\n", "<br>\n")+"</p>")
	}
	return strings.Join(out, "\n")
}

// classicBody reports a raw body written in the classic editor: no page
// builder, no block editor markup and no rebuilt builder widgets. Only those
// get WordPress's full wpautop; builder and block bodies keep autop.
func classicBody(orig string, res *Converted) bool {
	return len(res.Builders) == 0 && len(res.Rebuilt) == 0 && len(res.NotRebuilt) == 0 &&
		!strings.Contains(orig, "<!-- wp:") && !strings.Contains(orig, "[vc_") && !strings.Contains(orig, "[et_pb_")
}

// String summarises the conversion for logs.
func (c Converted) String() string {
	return fmt.Sprintf("embeds=%d shortcodes=%v forms=%v builders=%v", c.Embeds, c.Shortcodes, c.Forms, c.Builders)
}
