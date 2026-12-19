package wpimport

import (
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// Caps of the text props of the builder kinds.
const (
	maxDiviHeading  = 20000
	maxDiviRich     = 100000
	maxDiviQuote    = 5000
	maxDiviURL      = 2048
	maxDiviAlt      = 2000
	maxDiviLabel    = 200
	maxDiviStatVal  = 40
	maxDiviTabLabel = 100
)

// diviEnv is what the tree walk needs from the importer.
type diviEnv struct {
	media    map[string]Media  // MediaByID, gallery ids
	forms    map[string]string // form key -> slug
	palette  diviPalette
	mediaURL func(string) string // source URL -> Hatamoto URL ("" unknown)
	rewrite  func(html string) string
	href     func(string) string // link rewrite for button and image links
	raw      bool                // module text is a raw body: autop it
	plain    bool                // module text is converted already: no shortcode pass
}

// diviStats is what one page's conversion did.
type diviStats struct {
	Mapped        int
	Dropped       []string // bare shortcode names whose text was kept
	Forms         []string // slugs of the contact forms placed
	StylesDropped int
}

// diviDoc maps the tree to a page_doc. reason is not empty when the doc breaks
// a limit; the caller then writes no page_doc.
func diviDoc(root *diviNode, env diviEnv) (doc *builder.Doc, st diviStats, reason string) {
	b := &diviBuilder{env: env}
	nodes := b.kids(root.Kids, 1)
	st = b.st
	if b.fail != "" {
		return nil, st, b.fail
	}
	if len(nodes) == 0 {
		return nil, st, "no content"
	}
	n := 0
	var number func(ns []*builder.Node)
	number = func(ns []*builder.Node) {
		for _, node := range ns {
			n++
			node.ID = "dv-" + strconv.Itoa(n)
			number(node.C)
		}
	}
	number(nodes)
	if n > builder.MaxNodes {
		return nil, st, "too many nodes"
	}
	doc = &builder.Doc{V: 2, Nodes: nodes}
	raw, err := jsonx.Marshal(doc)
	if err != nil {
		return nil, st, "not valid"
	}
	if len(raw) > builder.MaxBytes {
		return nil, st, "too large"
	}
	return doc, st, ""
}

// diviCheckDoc runs the checks the write seam runs, on a copy of doc.
func diviCheckDoc(doc *builder.Doc) error {
	raw, err := jsonx.Marshal(doc)
	if err != nil {
		return err
	}
	cp, err := builder.ParseExact(raw)
	if err != nil {
		return err
	}
	if err := cp.CheckSettings(); err != nil {
		return err
	}
	entity.SanitizeDocComponents(cp)
	return entity.CheckSanitisedLength(cp)
}

type diviBuilder struct {
	env  diviEnv
	st   diviStats
	fail string
	onBg int // boxes with a background around the module being converted
}

func (b *diviBuilder) failWith(reason string) {
	if b.fail == "" {
		b.fail = reason
	}
}

func (b *diviBuilder) drop(name string) {
	if !slices.Contains(b.st.Dropped, name) {
		b.st.Dropped = append(b.st.Dropped, name)
	}
}

// divPlain is s as one line of plain text, capped.
func divPlain(s string, n int) string { return capRunes(stripTags(s), n) }

func nodeHeight(n *builder.Node) int {
	h := 0
	for _, c := range n.C {
		h = max(h, nodeHeight(c))
	}
	return h + 1
}

// kids converts a run of siblings placed at depth. Consecutive toggles share
// one accordion.
func (b *diviBuilder) kids(ks []*diviNode, depth int) []*builder.Node {
	var out []*builder.Node
	for i := 0; i < len(ks); i++ {
		if ks[i].Name != "et_pb_toggle" || diviSomeDevices(ks[i]) {
			out = append(out, diviHideOn(ks[i], b.node(ks[i], depth))...)
			continue
		}
		j := i
		for j < len(ks) && ks[j].Name == "et_pb_toggle" && !diviSomeDevices(ks[j]) {
			j++
		}
		out = append(out, b.toggles(ks[i:j], depth)...)
		i = j - 1
	}
	return out
}

// node converts one module; a subtree that would pass the depth limit becomes
// one html node of its text.
func (b *diviBuilder) node(n *diviNode, depth int) []*builder.Node {
	snap := b.st
	nodes := b.lightText(n, b.convert(n, depth))
	h := 0
	for _, x := range nodes {
		h = max(h, nodeHeight(x))
	}
	if depth+h-1 <= builder.MaxDepth {
		return nodes
	}
	b.st = snap
	b.drop(diviName(n.Name))
	return b.htmlNodes(diviFlatText(n, b))
}

// diviFlatText is the text attributes and content of n and everything inside it.
func diviFlatText(n *diviNode, b *diviBuilder) string {
	var sb strings.Builder
	var walk func(*diviNode)
	walk = func(n *diviNode) {
		sb.WriteString(b.textAttrs(n))
		sb.WriteString(b.body(n.Inner))
		for _, k := range n.Kids {
			walk(k)
		}
	}
	walk(n)
	return sb.String()
}

// shortcodes runs module HTML through the converter of the body path: forms
// become [form slug], caption and embed are handled, any other shortcode is
// removed and reported. Run it once per text: its own [form] output would be
// removed as unknown by a second pass.
func (b *diviBuilder) shortcodes(s string) string {
	if b.env.plain {
		return s
	}
	opts := []ConvertOption{WithMedia(b.env.media)}
	if len(b.env.forms) > 0 {
		opts = append(opts, WithForms(b.env.forms))
	}
	c := Convert(s, false, opts...)
	for _, name := range c.Shortcodes {
		b.drop(name)
	}
	return c.HTML
}

// textAttrs is the visible text attributes of n as paragraphs.
func (b *diviBuilder) textAttrs(n *diviNode) string {
	var sb strings.Builder
	for _, key := range diviTextAttrs {
		if v := diviText(n.Attrs[key]); v != "" {
			sb.WriteString("<p>" + v + "</p>")
		}
	}
	return b.shortcodes(sb.String())
}

// body is module text as block HTML, rewritten for the new site.
func (b *diviBuilder) body(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if b.env.raw || !strings.Contains(s, "<p") {
		s = autop(s)
	}
	s = b.shortcodes(s)
	if b.env.rewrite != nil {
		s = b.env.rewrite(s)
	}
	return s
}

func (b *diviBuilder) htmlNode(s string, rewrite bool) *builder.Node {
	if rewrite && b.env.rewrite != nil {
		s = b.env.rewrite(s)
	}
	if len([]rune(s)) > maxDiviRich {
		b.failWith("text too long")
	}
	return &builder.Node{T: "html", P: map[string]any{"html": s}}
}

var diviFormShortcodeRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?:<p>\s*)?\[form slug=(?:"|&#34;|&quot;)([^"&\]]*)(?:"|&#34;|&quot;)\](?:\s*</p>)?`)
})

// htmlNodes is s as html nodes with each [form slug] the shortcode pass wrote
// pulled out into a form node: the html widget does not expand shortcodes.
func (b *diviBuilder) htmlNodes(s string) []*builder.Node {
	ms := diviFormShortcodeRe().FindAllStringSubmatchIndex(s, -1)
	if ms == nil {
		return []*builder.Node{b.htmlNode(s, false)}
	}
	var out []*builder.Node
	chunk := func(h string) {
		if strings.TrimSpace(h) != "" {
			out = append(out, b.htmlNode(h, false))
		}
	}
	last := 0
	for _, m := range ms {
		chunk(s[last:m[0]])
		out = append(out, &builder.Node{T: "form", P: map[string]any{"slug": html.UnescapeString(s[m[2]:m[3]])}})
		last = m[1]
	}
	chunk(s[last:])
	return out
}

// richtext is HTML as richtext nodes, split on top-level blocks to stay under
// the cap; a heading becomes a heading node when headings is set.
func (b *diviBuilder) richtext(s string, headings bool) []*builder.Node {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if b.env.raw || !strings.Contains(s, "<p") {
		s = autop(s)
	}
	s = b.shortcodes(s)
	top, err := xhtml.ParseFragment(strings.NewReader(s), &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Body, Data: "body"})
	if err != nil {
		top = nil
	}
	var out []*builder.Node
	var run strings.Builder
	runLen := 0 // runes in run
	flush := func() {
		if h := strings.TrimSpace(run.String()); h != "" {
			out = append(out, &builder.Node{T: "richtext", P: map[string]any{"html": h}})
		}
		run.Reset()
		runLen = 0
	}
	for _, t := range top {
		if headings && t.Type == xhtml.ElementNode && len(t.Data) == 2 && t.Data[0] == 'h' && t.Data[1] >= '1' && t.Data[1] <= '6' {
			flush()
			var inner strings.Builder
			for c := t.FirstChild; c != nil; c = c.NextSibling {
				_ = xhtml.Render(&inner, c)
			}
			if text := divPlain(inner.String(), maxDiviHeading); text != "" {
				out = append(out, &builder.Node{T: "heading", P: map[string]any{"text": text, "level": int(t.Data[1] - '0')}})
			}
			continue
		}
		var piece strings.Builder
		_ = xhtml.Render(&piece, t)
		h := piece.String()
		if b.env.rewrite != nil {
			h = b.env.rewrite(h)
		}
		hLen := utf8.RuneCountInString(h)
		if run.Len() > 0 && runLen+hLen > maxDiviRich {
			flush()
		}
		// One block over the cap is cut; the doc check reports a doc still too long once cleaned.
		for r := []rune(h); len(r) > maxDiviRich; r = r[maxDiviRich:] {
			run.WriteString(string(r[:maxDiviRich]))
			flush()
			h = string(r[maxDiviRich:])
		}
		run.WriteString(h)
		runLen += utf8.RuneCountInString(h)
	}
	flush()
	return out
}

func (b *diviBuilder) style(a map[string]string) map[string]map[string]string {
	s, dropped := diviStyle(a, b.env.palette, b.env.mediaURL)
	b.st.StylesDropped += dropped
	return s
}

// safeLink is the rewritten link of u, or "" when it is not usable.
func (b *diviBuilder) safeLink(u string) string {
	u = strings.TrimSpace(html.UnescapeString(u))
	if !diviSafeURL(u) {
		return ""
	}
	if b.env.href != nil {
		u = b.env.href(u)
	}
	if len(u) > maxDiviURL {
		return ""
	}
	return u
}

func (b *diviBuilder) image(src, alt, link, newWindow string) *builder.Node {
	src = strings.TrimSpace(html.UnescapeString(src))
	if !diviSafeURL(src) {
		return nil
	}
	if b.env.mediaURL != nil {
		u := b.env.mediaURL(src)
		if u == "" && wpContentURL(src) {
			return nil // as in a body, a file of the old site that did not import is dropped, not hot-linked
		}
		if u != "" {
			src = u
		}
	}
	if len(src) > maxDiviURL {
		return nil
	}
	p := map[string]any{"src": src, "alt": divPlain(alt, maxDiviAlt)}
	if h := b.safeLink(link); h != "" {
		p["href"] = h
		if newWindow == "on" {
			p["target"] = "_blank"
		}
	}
	return &builder.Node{T: "image", P: p}
}

func (b *diviBuilder) button(text, href, newWindow string) []*builder.Node {
	text = divPlain(text, maxDiviHeading)
	if text == "" {
		return nil
	}
	h := b.safeLink(href)
	if h == "" {
		return []*builder.Node{{T: "richtext", P: map[string]any{"html": "<p>" + html.EscapeString(text) + "</p>"}}}
	}
	p := map[string]any{"text": text, "href": h}
	if newWindow == "on" {
		p["target"] = "_blank"
	}
	return []*builder.Node{{T: "button", P: p}}
}

func (b *diviBuilder) box(tag string, s map[string]map[string]string, c []*builder.Node) *builder.Node {
	n := &builder.Node{T: "container", S: s, C: c}
	if tag != "" {
		n.P = map[string]any{"tag": tag}
	}
	return n
}

// withKids appends the modules left unclosed inside a leaf module.
func (b *diviBuilder) withKids(out []*builder.Node, n *diviNode, depth int) []*builder.Node {
	return append(out, b.kids(n.Kids, depth)...)
}

func (b *diviBuilder) convert(n *diviNode, depth int) []*builder.Node {
	a := n.Attrs
	switch n.Name {
	case "":
		return b.richtext(n.Inner, false)
	case "et_pb_group", "et_pb_group_carousel": // Divi 5: a box of modules
		b.st.Mapped++
		return []*builder.Node{b.box("", b.style(a), b.columnContent(n, depth+1))}
	case "et_pb_section", "et_pb_fullwidth_section":
		b.st.Mapped++
		return []*builder.Node{b.section(n, depth)}
	case "et_pb_row", "et_pb_row_inner":
		b.st.Mapped++
		return b.row(n, depth)
	case "et_pb_column", "et_pb_column_inner":
		b.st.Mapped++
		return []*builder.Node{b.column(n, depth)}
	case "et_pb_text":
		b.st.Mapped++
		return b.withKids(b.richtext(n.Inner, true), n, depth)
	case "et_pb_image":
		b.st.Mapped++
		var out []*builder.Node
		if img := b.image(a["src"], a["alt"], a["url"], a["url_new_window"]); img != nil {
			out = append(out, img)
		}
		return b.withKids(out, n, depth)
	case "et_pb_button":
		b.st.Mapped++
		return b.withKids(b.button(a["button_text"], a["button_url"], a["url_new_window"]), n, depth)
	case "et_pb_divider":
		b.st.Mapped++
		return b.withKids([]*builder.Node{{T: "divider"}}, n, depth)
	case "et_pb_map", "et_pb_fullwidth_map":
		b.st.Mapped++
		return b.mapPins(n, depth)
	case "et_pb_blog":
		if l := diviBlogLoop(a); l != nil {
			b.st.Mapped++
			return b.withKids([]*builder.Node{l}, n, depth)
		}
	case "et_pb_video":
		return b.withKids(b.video(n), n, depth)
	case "et_pb_gallery":
		b.st.Mapped++
		return b.withKids(b.gallery(a["gallery_ids"]), n, depth)
	case "et_pb_number_counter":
		b.st.Mapped++
		p := map[string]any{"value": divPlain(a["number"], maxDiviStatVal), "label": divPlain(a["title"], maxDiviLabel)}
		if a["percent_sign"] != "off" {
			p["suffix"] = "%"
		}
		return b.withKids([]*builder.Node{{T: "stat", P: p}}, n, depth)
	case "et_pb_code", "et_pb_fullwidth_code":
		b.st.Mapped++
		return b.withKids(b.htmlNodes(b.shortcodes(strings.TrimSpace(n.Inner))), n, depth)
	case "et_pb_testimonial":
		b.st.Mapped++
		p := map[string]any{"text": divPlain(b.shortcodes(n.Inner), maxDiviQuote)}
		if v := divPlain(a["author"], maxDiviLabel); v != "" {
			p["cite"] = v
		}
		var roles []string
		for _, k := range []string{"job_title", "company_name"} {
			if v := divPlain(a[k], maxDiviLabel); v != "" {
				roles = append(roles, v)
			}
		}
		if role := capRunes(strings.Join(roles, ", "), maxDiviLabel); role != "" {
			p["role"] = role
		}
		return b.withKids(b.portrait(a, &builder.Node{T: "quote", P: p}), n, depth)
	case "et_pb_blurb":
		b.st.Mapped++
		return b.withKids([]*builder.Node{b.blurb(n)}, n, depth)
	case "et_pb_cta":
		b.st.Mapped++
		var c []*builder.Node
		c = b.heading(c, a["title"], 2)
		c = append(c, b.richtext(n.Inner, false)...)
		c = append(c, b.button(a["button_text"], a["button_url"], a["url_new_window"])...)
		s := b.style(a)
		if diviHasBg(s) {
			s = diviDefaults(s, "pt", "space-8", "pr", "space-8", "pb", "space-8", "pl", "space-8", "gap", "space-4", "ta", "center", "ai", "center")
		}
		return b.withKids([]*builder.Node{b.box("", s, c)}, n, depth)
	case "et_pb_fullwidth_header":
		b.st.Mapped++
		return b.withKids([]*builder.Node{b.header(n)}, n, depth)
	case "et_pb_menu", "et_pb_fullwidth_menu":
		b.st.Mapped++
		return b.withKids([]*builder.Node{b.menu(n)}, n, depth)
	case "et_pb_accordion":
		b.st.Mapped++
		return b.accordion(n, depth)
	case "et_pb_toggle":
		return b.toggles([]*diviNode{n}, depth)
	case "et_pb_counters", "et_pb_circle_counter", "et_pb_countdown_timer", "et_pb_team_member", "et_pb_slider",
		"et_pb_fullwidth_slider", "et_pb_slide", "et_pb_social_media_follow", "et_pb_audio":
		b.st.Mapped++
		return b.module(n, depth)
	case "et_pb_tabs":
		b.st.Mapped++
		return b.tabs(n, depth)
	case "et_pb_pricing_tables":
		b.st.Mapped++
		return b.pricingTables(n, depth)
	case "et_pb_pricing_table":
		b.st.Mapped++
		return b.withKids([]*builder.Node{b.pricingTable(n)}, n, depth)
	case "et_pb_contact_form":
		id := diviFormID(n)
		slug := b.env.forms[formRef{Plugin: PluginDivi, ID: id}.Key()]
		if slug == "" {
			b.drop(n.Name)
			return nil
		}
		b.st.Mapped++
		b.st.Forms = append(b.st.Forms, slug)
		return append(b.heading(nil, a["title"], 2), &builder.Node{T: "form", P: map[string]any{"slug": slug}})
	}
	// Any other module keeps its text.
	b.drop(diviName(n.Name))
	text := b.textAttrs(n)
	inner := b.body(n.Inner)
	var out []*builder.Node
	if text+inner != "" {
		out = b.htmlNodes(text + inner)
	}
	return b.withKids(out, n, depth)
}

// heading appends a heading node for a title attribute.
func (b *diviBuilder) heading(c []*builder.Node, title string, level int) []*builder.Node {
	if t := divPlain(title, maxDiviHeading); t != "" {
		c = append(c, &builder.Node{T: "heading", P: map[string]any{"text": t, "level": level}})
	}
	return c
}

// Divi's stylesheet gives every section and row room, and the attributes only
// hold what the owner changed. These are its defaults in the builder's steps:
// a section is padded by 4% (about 50px), a row is centred at the site width,
// and modules have space between them.
const (
	diviSectionPad = "space-9"
	diviRowGap     = "space-8"
	diviModuleGap  = "space-6"
)

// diviDefaults sets the key, value pairs kv on the base breakpoint of s where
// the owner set nothing.
func diviDefaults(s map[string]map[string]string, kv ...string) map[string]map[string]string {
	if s == nil {
		s = map[string]map[string]string{}
	}
	if s["base"] == nil {
		s["base"] = map[string]string{}
	}
	for i := 0; i+1 < len(kv); i += 2 {
		if _, ok := s["base"][kv[i]]; !ok {
			s["base"][kv[i]] = kv[i+1]
		}
	}
	return s
}

func diviHasBg(s map[string]map[string]string) bool {
	return s["base"]["bg"] != "" || s["base"]["bgimg"] != ""
}

// on runs f for what stands inside a box styled s.
func (b *diviBuilder) on(s map[string]map[string]string, f func() []*builder.Node) []*builder.Node {
	if diviHasBg(s) {
		b.onBg++
		defer func() { b.onBg-- }()
	}
	return f()
}

// contained puts c into a centred box of the site width.
func (b *diviBuilder) contained(c []*builder.Node) *builder.Node {
	// The section is a flex column: without a width, the auto margins shrink the box to its content.
	return b.box("", diviDefaults(map[string]map[string]string{"base": cloneStyle(elBoxStyle)}, "w", "100%", "gap", diviRowGap), c)
}

// section maps a section. Its background runs edge to edge and its rows sit in
// a centred box; the modules of a fullwidth section bring their own.
func (b *diviBuilder) section(n *diviNode, depth int) *builder.Node {
	s := b.style(n.Attrs)
	if n.Name == "et_pb_fullwidth_section" || n.Attrs["fullwidth"] == "on" {
		return b.box("section", s, b.on(s, func() []*builder.Node {
			return append(b.richtext(n.Inner, false), b.kids(n.Kids, depth+1)...)
		}))
	}
	c := b.on(s, func() []*builder.Node {
		return append(b.richtext(n.Inner, false), b.kids(n.Kids, depth+2)...)
	})
	if len(c) == 0 {
		return b.box("section", s, nil)
	}
	return b.box("section", diviDefaults(s, "pt", diviSectionPad, "pb", diviSectionPad), []*builder.Node{b.contained(c)})
}

// column maps a column placed at depth.
func (b *diviBuilder) column(n *diviNode, depth int) *builder.Node {
	s := b.style(n.Attrs)
	c := b.on(s, func() []*builder.Node { return b.columnContent(n, depth+1) })
	return b.box("", diviDefaults(s, "gap", diviModuleGap), c)
}

// lightText gives the nodes of a module with Divi's light text white text.
// Divi calls that a "dark" background layout; it is the default of the
// fullwidth header and the call to action. It only applies on a background
// that came across: white text on nothing would not be readable.
func (b *diviBuilder) lightText(n *diviNode, nodes []*builder.Node) []*builder.Node {
	layout := n.Attrs["background_layout"]
	if layout == "" && (n.Name == "et_pb_fullwidth_header" || n.Name == "et_pb_cta") {
		layout = "dark"
	}
	if layout != "dark" {
		return nodes
	}
	for _, x := range nodes {
		if b.onBg > 0 || diviHasBg(x.S) {
			x.S = diviDefaults(x.S, "color", "#ffffff")
		}
	}
	return nodes
}

// columnContent is what a column holds: its text, then its modules.
func (b *diviBuilder) columnContent(n *diviNode, depth int) []*builder.Node {
	c := b.richtext(n.Inner, false)
	return append(c, b.kids(n.Kids, depth)...)
}

func diviIsColumn(n *diviNode) bool {
	return n.Name == "et_pb_column" || n.Name == "et_pb_column_inner"
}

// row maps a row: one column unwraps into the parent, 2 to 6 become columns.
func (b *diviBuilder) row(n *diviNode, depth int) []*builder.Node {
	var cols []*diviNode
	for _, k := range n.Kids {
		if diviIsColumn(k) {
			cols = append(cols, k)
		}
	}
	rowStyle := b.style(n.Attrs)
	if diviHasBg(rowStyle) {
		b.onBg++
		defer func() { b.onBg-- }()
	}
	var out []*builder.Node
	out = append(out, b.richtext(n.Inner, false)...)
	inner := depth // depth of what the row yields
	if rowStyle != nil {
		inner = depth + 1
	}
	switch {
	case len(cols) == len(n.Kids) && len(cols) == 1:
		b.st.Mapped++
		c := cols[0]
		if s := b.style(c.Attrs); s != nil {
			kids := b.on(s, func() []*builder.Node { return b.columnContent(c, inner+1) })
			out = append(out, b.box("", diviDefaults(s, "gap", diviModuleGap), kids))
		} else {
			out = append(out, b.columnContent(c, inner)...)
		}
	case len(cols) == len(n.Kids) && len(cols) >= 2 && len(cols) <= 6:
		sty := map[string]map[string]string(nil)
		if gtc := diviColumnsGtc(cols); gtc != "" && builder.ValidateStyleValue("gtc", gtc) == nil {
			sty = map[string]map[string]string{"base": {"gtc": gtc}}
		}
		cn := &builder.Node{T: "columns", P: map[string]any{"count": len(cols)}, S: sty}
		for _, c := range cols {
			b.st.Mapped++
			cn.C = append(cn.C, b.column(c, inner+1))
		}
		for i, c := range cols {
			diviHideOn(c, cn.C[i:i+1])
		}
		out = append(out, cn)
	default:
		// Stray content or too many columns: stack them.
		for _, k := range n.Kids {
			if diviIsColumn(k) {
				b.st.Mapped++
				out = append(out, b.column(k, inner))
			} else {
				out = append(out, b.node(k, inner)...)
			}
		}
	}
	if rowStyle != nil {
		return []*builder.Node{b.box("", diviDefaults(rowStyle, "gap", diviModuleGap), out)}
	}
	return out
}

// diviColumnsGtc turns column types (1_3, 2_3) into whole fr tracks ("1fr
// 2fr"); "" when the columns are equal or the types are not usable.
func diviColumnsGtc(cols []*diviNode) string {
	const lcm = 60 // a multiple of every denominator 1..6
	w := make([]int, len(cols))
	sum := 0
	for i, c := range cols {
		num, den, ok := strings.Cut(strings.TrimSpace(c.Attrs["type"]), "_")
		a, err1 := strconv.Atoi(num)
		d, err2 := strconv.Atoi(den)
		if !ok || err1 != nil || err2 != nil || a < 1 || d < 1 || d > 6 || a > d {
			return ""
		}
		w[i] = a * lcm / d
		sum += w[i]
	}
	if sum != lcm {
		return ""
	}
	g := 0
	for _, x := range w {
		g = gcd(g, x)
	}
	parts := make([]string, len(w))
	equal := true
	for i, x := range w {
		x /= g
		if x > 12 {
			return ""
		}
		equal = equal && x == w[0]/g
		parts[i] = strconv.Itoa(x) + "fr"
	}
	if equal {
		return ""
	}
	return strings.Join(parts, " ")
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func (b *diviBuilder) video(n *diviNode) []*builder.Node {
	src := strings.TrimSpace(html.UnescapeString(n.Attrs["src"]))
	switch {
	case !diviSafeURL(src):
		return nil
	case (youtubeRe().MatchString(src) || vimeoRe().MatchString(src)) && len(src) <= maxDiviURL:
		b.st.Mapped++
		return []*builder.Node{{T: "video", P: map[string]any{"url": src}}}
	}
	b.drop(n.Name)
	e := html.EscapeString(src)
	return []*builder.Node{{T: "html", P: map[string]any{"html": `<p><a href="` + e + `">` + e + `</a></p>`}}}
}

func (b *diviBuilder) gallery(ids string) []*builder.Node {
	g := &builder.Node{T: "gallery"}
	for _, id := range strings.Split(html.UnescapeString(ids), ",") {
		id = strings.TrimSpace(id)
		m, ok := b.env.media[id]
		if !vcImageID(id) || !ok || m.URL == "" {
			continue
		}
		if img := b.image(m.URL, m.Alt, "", ""); img != nil {
			g.C = append(g.C, img)
		}
	}
	if len(g.C) == 0 {
		return nil
	}
	return []*builder.Node{g}
}

func (b *diviBuilder) blurb(n *diviNode) *builder.Node {
	a := n.Attrs
	var c []*builder.Node
	if img := b.image(a["image"], a["title"], "", ""); img != nil {
		c = append(c, img)
	}
	level := 4
	if l := strings.TrimPrefix(strings.ToLower(a["header_level"]), "h"); len(l) == 1 && l[0] >= '1' && l[0] <= '6' {
		level = int(l[0] - '0')
	}
	c = b.heading(c, a["title"], level)
	c = append(c, b.richtext(n.Inner, false)...)
	s := b.style(a)
	if s == nil {
		s = map[string]map[string]string{}
	}
	if s["base"] == nil {
		s["base"] = map[string]string{}
	}
	s["base"]["dir"] = "column"
	box := b.box("", s, c)
	box.P = map[string]any{"layout": "flex"}
	return box
}

func (b *diviBuilder) header(n *diviNode) *builder.Node {
	a := n.Attrs
	var c []*builder.Node
	c = b.heading(c, a["title"], 1)
	inner := strings.TrimSpace(n.Inner)
	if inner != "" && !strings.Contains(inner, "<p") {
		inner = autop(inner) // the joined text has the subhead's <p>, which richtext takes as already split
	}
	c = append(c, b.richtext(diviTextHTML(a["subhead"])+inner, false)...)
	var btns []*builder.Node
	for _, p := range []string{"button_one", "button_two"} {
		for _, x := range b.button(a[p+"_text"], a[p+"_url"], "") {
			if x.T == "button" {
				btns = append(btns, x)
			}
		}
	}
	if len(btns) > 0 {
		c = append(c, &builder.Node{T: "buttons", C: btns})
	}
	s := diviDefaults(b.style(a), "pt", diviSectionPad, "pb", diviSectionPad)
	if img := b.image(a["header_image_url"], a["image_alt_text"], "", ""); img != nil {
		if strings.EqualFold(strings.TrimSpace(a["text_orientation"]), "center") {
			c = append(c, img) // Divi sets it under centred text, else beside the text
		} else {
			text := b.box("", diviDefaults(nil, "gap", "space-4"), c)
			c = []*builder.Node{{T: "columns", P: map[string]any{"count": 2}, C: []*builder.Node{text, b.box("", nil, []*builder.Node{img})}}}
		}
	}
	box := b.contained(c)
	box.S["base"]["gap"] = "space-4"
	return b.box("div", s, []*builder.Node{box})
}

// diviTextHTML is an attribute value as a paragraph, "" when empty.
func diviTextHTML(v string) string {
	if t := diviText(v); t != "" {
		return "<p>" + t + "</p>"
	}
	return ""
}

func (b *diviBuilder) item(title string, open bool, inner string) *builder.Node {
	it := &builder.Node{T: "accorditem", P: map[string]any{"title": divPlain(title, maxDiviLabel), "open": open}}
	it.C = b.richtext(inner, false)
	return it
}

func (b *diviBuilder) accordion(n *diviNode, depth int) []*builder.Node {
	acc := &builder.Node{T: "accordion", P: map[string]any{"single": true}}
	var rest []*diviNode
	for _, k := range n.Kids {
		if k.Name == "et_pb_accordion_item" {
			b.st.Mapped++
			acc.C = append(acc.C, b.item(k.Attrs["title"], k.Attrs["open"] == "on", k.Inner))
			rest = append(rest, k.Kids...) // modules left unclosed
		} else {
			rest = append(rest, k)
		}
	}
	return append([]*builder.Node{acc}, b.kids(rest, depth)...)
}

func (b *diviBuilder) toggles(ts []*diviNode, depth int) []*builder.Node {
	acc := &builder.Node{T: "accordion", P: map[string]any{"single": false}}
	var rest []*builder.Node
	for _, t := range ts {
		b.st.Mapped++
		acc.C = append(acc.C, b.item(t.Attrs["title"], t.Attrs["open"] == "on", t.Inner))
		rest = append(rest, b.kids(t.Kids, depth)...)
	}
	return append([]*builder.Node{acc}, rest...)
}

func (b *diviBuilder) tabs(n *diviNode, depth int) []*builder.Node {
	tabs := &builder.Node{T: "tabs"}
	var rest []*diviNode
	for _, k := range n.Kids {
		if k.Name == "et_pb_tab" {
			b.st.Mapped++
			tabs.C = append(tabs.C, &builder.Node{T: "tabpanel", P: map[string]any{"label": divPlain(k.Attrs["title"], maxDiviTabLabel)}, C: b.richtext(k.Inner, false)})
			rest = append(rest, k.Kids...)
		} else {
			rest = append(rest, k)
		}
	}
	return append([]*builder.Node{tabs}, b.kids(rest, depth)...)
}

// wpContentURL reports whether raw points into a wp-content or wp-includes tree.
func wpContentURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && IsWPContent(u.Path)
}
