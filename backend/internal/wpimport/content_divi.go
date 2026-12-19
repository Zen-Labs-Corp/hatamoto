package wpimport

import (
	"crypto/rand"
	"encoding/hex"
	"html"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// diviStripRe is the final safety net: whatever Divi tag the tree walk did not
// consume (a bound was hit, an attribute decoded to a tag) is removed.
var diviStripRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`\[/?et_pb_[^\[\]]*\]`)
})

// diviKnown are the modules the flattened body has a rule for; any other is
// reported as unknown (its text is kept all the same).
var diviKnown = map[string]bool{
	"et_pb_section": true, "et_pb_fullwidth_section": true, "et_pb_row": true, "et_pb_row_inner": true,
	"et_pb_column": true, "et_pb_column_inner": true, "et_pb_group": true, "et_pb_group_carousel": true,
	"et_pb_text": true, "et_pb_image": true, "et_pb_button": true, "et_pb_blurb": true, "et_pb_cta": true,
	"et_pb_testimonial": true, "et_pb_accordion": true, "et_pb_accordion_item": true, "et_pb_toggle": true,
	"et_pb_tabs": true, "et_pb_tab": true, "et_pb_video": true, "et_pb_gallery": true, "et_pb_divider": true,
	"et_pb_number_counter": true, "et_pb_code": true, "et_pb_fullwidth_code": true,
	"et_pb_fullwidth_header": true, "et_pb_contact_form": true,
	"et_pb_pricing_tables": true, "et_pb_pricing_table": true,
}

// divi rewrites the Divi shortcodes of s into plain HTML in reading order:
// layout is dropped, every text kept. A module it has no mapping for keeps its
// text attributes and content and is named in res.DiviUnknown. Nothing named
// et_pb_ survives.
func divi(s string, o *convertOpts, res *Converted, _ map[string]bool) string {
	root, _, dropped := parseDivi(s)
	res.Dropped = append(res.Dropped, dropped...)
	// A bound that was hit leaves the tree read so far: it is flattened all
	// the same, so only what lies past the bound loses its attribute text.
	f := &diviFlattener{o: o, res: res, unknown: map[string]bool{}, converted: map[string]bool{}}
	f.flat(root)
	out := f.b.String()
	for name := range f.unknown {
		res.DiviUnknown = append(res.DiviUnknown, name)
	}
	slices.Sort(res.DiviUnknown)
	for name := range f.converted {
		res.ShortcodesConverted = append(res.ShortcodesConverted, name)
	}
	slices.Sort(res.ShortcodesConverted)
	res.ShortcodesConverted = slices.Compact(res.ShortcodesConverted) // a body may also hold WPBakery
	slices.Sort(res.MissingImages)
	res.MissingImages = slices.Compact(res.MissingImages)
	out = diviStripRe().ReplaceAllString(out, o.vcBreak())
	// An unterminated tag is not matched above; defuse it without making a new one.
	return strings.ReplaceAll(out, "[et_pb_", "(et_pb_")
}

// nonce is the secret of this conversion's form placeholders.
func (o *convertOpts) nonce() string {
	if o.diviNonce == "" {
		var b [8]byte
		_, _ = rand.Read(b[:])
		o.diviNonce = hex.EncodeToString(b[:])
	}
	return o.diviNonce
}

type diviFlattener struct {
	b         strings.Builder
	o         *convertOpts
	res       *Converted
	unknown   map[string]bool
	converted map[string]bool // known modules turned into HTML, by name
}

// diviText is an attribute value as escaped text.
func diviText(v string) string { return html.EscapeString(strings.TrimSpace(html.UnescapeString(v))) }

// diviSafeURL reports whether u may be written into an href or src. Browsers
// ignore control characters and whitespace in a scheme, so they are removed
// before the scheme is read.
func diviSafeURL(u string) bool {
	l := strings.Map(func(r rune) rune {
		if r <= ' ' || r == 0x7f || unicode.IsSpace(r) || unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToLower(u))
	if l == "" {
		return false
	}
	for _, bad := range []string{"javascript:", "data:", "vbscript:"} {
		if strings.HasPrefix(l, bad) {
			return false
		}
	}
	return true
}

// block writes an HTML chunk of the source as its own block. A raw body is
// split into paragraphs by the autop pass that follows; a rendered chunk that
// lost its <p> wrapper (it sat inside the shortcode's own paragraph) gets it here.
func (f *diviFlattener) block(s string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return
	}
	if !f.o.raw && !strings.Contains(s, "<p") {
		s = autop(s)
	}
	f.b.WriteString("\n\n" + s + "\n\n")
}

func (f *diviFlattener) kids(n *diviNode) {
	for _, k := range n.Kids {
		f.flat(k)
	}
}

func (f *diviFlattener) flat(n *diviNode) {
	start := f.b.Len()
	switch n.Name {
	case "", "et_pb_section", "et_pb_fullwidth_section", "et_pb_row", "et_pb_row_inner", "et_pb_column", "et_pb_column_inner",
		"et_pb_group", "et_pb_group_carousel":
		if n.Name != "" {
			f.res.Divi++
			f.converted[n.Name] = true
		}
		f.block(n.Inner)
		f.kids(n)
		return
	case "et_pb_text", "et_pb_code", "et_pb_fullwidth_code":
		f.res.Divi++
		f.converted[n.Name] = true
		f.block(n.Inner)
		f.kids(n)
		return
	case "et_pb_divider":
		f.res.Divi++
		f.b.WriteString("\n\n<hr>\n\n")
		f.markWritten(n.Name, start)
		f.kids(n) // a module left unclosed holds the ones after it
	case "et_pb_image":
		f.res.Divi++
		f.image(n.Attrs["src"], n.Attrs["alt"], n.Attrs["url"])
		f.markWritten(n.Name, start)
		f.kids(n) // a module left unclosed holds the ones after it
	case "et_pb_button":
		f.res.Divi++
		f.link(n.Attrs["button_text"], n.Attrs["button_url"])
		f.markWritten(n.Name, start)
		f.kids(n) // a module left unclosed holds the ones after it
		return    // button_text is one of diviTextAttrs: going on would write it again
	case "et_pb_video":
		f.res.Divi++
		f.video(n.Attrs["src"])
		f.markWritten(n.Name, start)
		f.kids(n) // a module left unclosed holds the ones after it
	case "et_pb_gallery":
		f.res.Divi++
		f.gallery(n.Attrs["gallery_ids"])
		f.markWritten(n.Name, start)
		f.kids(n) // a module left unclosed holds the ones after it
	case "et_pb_contact_form":
		f.res.Divi++
		f.form(n)
		f.markWritten(n.Name, start)
		// What follows a tag cut inside the form hangs on the form.
		f.block(n.Inner)
		for _, k := range n.Kids {
			if k.Name == "" {
				f.flat(k)
			}
		}
		return
	}
	f.res.Divi++
	if n.Name == "et_pb_pricing_table" {
		if t := diviText(n.Attrs["title"]); t != "" {
			f.b.WriteString("\n\n<h3>" + t + "</h3>")
		}
		f.b.WriteString("\n\n" + diviTextHTML(n.Attrs["subtitle"]) + diviPriceHTML(n.Attrs) + diviPricingItems(n.Inner) + "\n\n")
		f.link(n.Attrs["button_text"], n.Attrs["button_url"])
		f.markWritten(n.Name, start)
		f.kids(n) // a module left unclosed holds the ones after it
		return
	}
	if !diviKnown[n.Name] {
		f.unknown[n.Name] = true
	}
	if n.Name == "et_pb_fullwidth_header" {
		f.image(n.Attrs["header_image_url"], n.Attrs["image_alt_text"], "")
	}
	if n.Name == "et_pb_blurb" {
		f.image(n.Attrs["image"], n.Attrs["title"], "")
	}
	for _, key := range diviTextAttrs {
		v := n.Attrs[key]
		if strings.TrimSpace(html.UnescapeString(v)) == "" {
			continue
		}
		switch {
		case strings.HasPrefix(key, "button") && strings.HasSuffix(key, "_text"):
			f.link(v, n.Attrs[strings.TrimSuffix(key, "_text")+"_url"])
		case key == "title" || key == "heading":
			f.b.WriteString("\n\n<h3>" + diviText(v) + "</h3>\n\n")
		default:
			f.b.WriteString("\n\n<p>" + diviText(v) + "</p>\n\n")
		}
	}
	f.block(n.Inner)
	f.kids(n)
	f.markWritten(n.Name, start) // after the children: a wrapper counts when they wrote
}

// markWritten counts a known module as converted once it has written output
// since start; a module whose content was unusable or removed is not.
func (f *diviFlattener) markWritten(name string, start int) {
	if diviKnown[name] && f.b.Len() > start {
		f.converted[name] = true
	}
}

func (f *diviFlattener) image(src, alt, href string) {
	src = strings.TrimSpace(html.UnescapeString(src))
	if !diviSafeURL(src) {
		return
	}
	img := `<img src="` + html.EscapeString(src) + `" alt="` + diviText(alt) + `">`
	if href = strings.TrimSpace(html.UnescapeString(href)); diviSafeURL(href) {
		img = `<a href="` + html.EscapeString(href) + `">` + img + `</a>`
	}
	f.b.WriteString("\n\n<p>" + img + "</p>\n\n")
}

// link writes a button as a paragraph with a link, or its text alone without a usable URL.
func (f *diviFlattener) link(text, href string) {
	text = diviText(text)
	if text == "" {
		return
	}
	if href = strings.TrimSpace(html.UnescapeString(href)); !diviSafeURL(href) {
		f.b.WriteString("\n\n<p>" + text + "</p>\n\n")
		return
	}
	f.b.WriteString("\n\n<p><a href=\"" + html.EscapeString(href) + "\">" + text + "</a></p>\n\n")
}

// video writes a YouTube or Vimeo address as a bare paragraph, the shape the
// embed pass turns into an iframe; any other address stays a link.
func (f *diviFlattener) video(src string) {
	src = strings.TrimSpace(html.UnescapeString(src))
	switch {
	case !diviSafeURL(src):
	case youtubeRe().MatchString(src) || vimeoRe().MatchString(src):
		f.b.WriteString("\n\n<p>" + html.EscapeString(src) + "</p>\n\n")
	default:
		f.b.WriteString("\n\n<p><a href=\"" + html.EscapeString(src) + "\">" + html.EscapeString(src) + "</a></p>\n\n")
	}
}

func (f *diviFlattener) gallery(ids string) {
	for _, id := range strings.Split(html.UnescapeString(ids), ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if !vcImageID(id) {
			f.res.MissingImages = append(f.res.MissingImages, "invalid")
			continue
		}
		m, ok := f.o.media[id]
		if !ok || m.URL == "" {
			f.res.MissingImages = append(f.res.MissingImages, id)
			continue
		}
		f.image(m.URL, m.Alt, "")
	}
}

// form writes the shortcode of the imported form. A form that was not
// imported is reported like any other form plugin's.
func (f *diviFlattener) form(n *diviNode) {
	ref := formRef{Plugin: PluginDivi, ID: diviFormID(n)}
	_, ok := f.o.forms[ref.Key()]
	if !ok {
		if !slices.Contains(f.res.Forms, "Divi") {
			f.res.Forms = append(f.res.Forms, "Divi")
		}
		return
	}
	// The shortcode is written by the converter after the shortcode scan, which
	// would strip it as an unknown tag.
	f.b.WriteString("\n\n<div data-divi-form=\"" + ref.ID + "\" data-divi-nonce=\"" + f.o.nonce() + "\"></div>\n\n")
}

// diviNonce reports whether the placeholder was written by this conversion's Divi pass.
func (c *converter) diviNonce(n *xhtml.Node) bool {
	return c.opts.diviNonce != "" && attr(n, "data-divi-nonce") == c.opts.diviNonce
}

// diviForm swaps the placeholder of an imported Divi form for its form shortcode.
func (c *converter) diviForm(n *xhtml.Node, id string) bool {
	ref := formRef{Plugin: PluginDivi, ID: id}
	slug := c.formSlug(ref)
	if slug == "" {
		return false
	}
	if c.replace == nil {
		c.replace = map[*xhtml.Node]*xhtml.Node{}
	}
	para := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.P, Data: "p"}
	para.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: c.replaceForm(ref, slug)})
	c.replace[n] = para
	return true
}
