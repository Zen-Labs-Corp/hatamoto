package wpimport

import (
	"html"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"

	"hatamoto.dev/core/internal/builder"
)

// Field length limits of the builder kinds this file fills (widgets/<kind>/schema.json).
const (
	elMaxHeading   = 20000 // heading text/html
	elMaxQuote     = 5000  // quote text
	elMaxLine      = 200   // quote cite/role, accorditem title
	elMaxTabLabel  = 100   // tabpanel label
	elMaxStatValue = 40    // stat value
	elMaxStatAffix = 20    // stat prefix/suffix
	elMaxCaption   = 300
	elMaxHref      = 2048 // href/src
	elMaxSlug      = 100  // form slug
	elMaxColumns   = 6    // columns kind takes 2..6
	elFrTotal      = 12   // gtc fr values are 1..12: column sizes are scaled to this total
	elDefaultSpace = 50   // Elementor's default spacer height, px
	// elNodeReserve is left under layoutMaxNodes when the budget counts as spent: open
	// ancestors, the rest of a composite widget and the overflow richtext are added after.
	elNodeReserve = 40
)

var elMediaRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^/media/([A-Za-z0-9_-]{1,40}/){0,2}[A-Za-z0-9_-]{1,64}\.(png|jpe?g|webp|avif|gif)$`)
})

// elSkipKeyParts are setting-key fragments whose values are styling, not text (D8).
var elSkipKeyParts = []string{
	"color", "size", "typography", "url", "link", "icon", "animation", "align", "background", "border",
	"padding", "margin", "type", "layout", "style", "skin", "position", "effect", "direction", "hover",
	"transition", "tag", "width", "height", "font", "nothing_found", "no_posts",
}

// elEditorKeys are names only an editor sees, and the default texts add-ons
// store on every widget.
var elEditorKeys = []string{"carousel_name", "slides_name", "menu_name", "gallery_title", "tooltip_content", "ha_cmc_text"}

// elDefaultTexts are button texts Elementor stores with a list of posts. They
// do nothing without the list; a text the owner wrote instead is kept.
var elDefaultTexts = []string{"Load More", "Loading...", "Read More »", "« Previous", "Next »", "Previous", "Next"}

// elBlockClosers are the tags a long richtext may be split after.
var elBlockClosers = []string{"</p>", "</div>", "</ul>", "</ol>", "</li>", "</table>", "</blockquote>", "</pre>", "</h1>", "</h2>", "</h3>", "</h4>", "</h5>", "</h6>"}

// elementorLayout maps a parsed Elementor tree to a doc. route is RouteJSON or RouteHTML.
func elementorLayout(els []elElement, route string, postID string, env layoutEnv) layoutResult {
	m := &elMapper{env: env, ids: &layoutIDs{}, postID: postID}
	shown := elShown(els)
	nodes := m.elements(shown, 1)
	nodes = append(nodes, m.flushOverflow()...)
	res := layoutResult{Builder: "Elementor", Route: route, Mapped: m.mapped, Dropped: m.dropped}
	if m.missing > 0 {
		m.note(strconv.Itoa(m.missing) + " image(s) not imported and left out")
	}
	if m.bullets > 0 {
		m.note(strconv.Itoa(m.bullets) + " icon list(s) show plain bullets instead of their icons")
	}
	if len(nodes) == 0 {
		res.Note = strings.Join(m.notes, "; ")
		return res
	}
	doc, note := finishLayout(nodes)
	if note == "" {
		note = strings.Join(m.notes, "; ")
	}
	res.Doc, res.Note = doc, note
	if doc != nil {
		res.DeviceOnly = elDeviceOnly(shown)
	}
	return res
}

// elMapper turns one element tree into builder nodes.
type elMapper struct {
	env      layoutEnv
	ids      *layoutIDs
	postID   string
	mapped   int      // widgets turned into native nodes
	nodes    int      // nodes created so far (budget: layoutMaxNodes less elNodeReserve)
	dropped  []string // widget display names without a native node, once each
	notes    []string
	missing  int      // wp-content images that could not be imported and were left out
	bullets  int      // icon lists whose icons could not be shown: they have plain bullets
	overflow []string // text of elements met after the node budget ran out
}

func (m *elMapper) mk(id, kind string, p map[string]any, s map[string]map[string]string, kids ...*builder.Node) *builder.Node {
	m.nodes++
	return &builder.Node{ID: id, T: kind, P: p, S: s, C: kids}
}

func (m *elMapper) full() bool { return m.nodes >= layoutMaxNodes-elNodeReserve }

func (m *elMapper) sub(id, suffix string) string { return m.ids.take("", id+"-"+suffix) }

func (m *elMapper) drop(name string) {
	for _, d := range m.dropped {
		if d == name {
			return
		}
	}
	m.dropped = append(m.dropped, name)
}

func (m *elMapper) note(s string) {
	for _, n := range m.notes {
		if n == s {
			return
		}
	}
	m.notes = append(m.notes, s)
}

// fits reports whether a subtree `levels` deep rooted at depth stays within builder.MaxDepth.
func fits(depth, levels int) bool { return depth+levels-1 <= builder.MaxDepth }

func (m *elMapper) elements(els []elElement, depth int) []*builder.Node {
	var out []*builder.Node
	for _, e := range els {
		out = append(out, m.element(e, depth)...)
	}
	return out
}

func (m *elMapper) element(e elElement, depth int) []*builder.Node {
	if m.full() {
		m.spill([]elElement{e})
		return nil
	}
	switch {
	case e.ElType == "section":
		return elHideOn(e.Settings, m.section(e, depth))
	case e.ElType == "container":
		return elHideOn(e.Settings, m.container(e, depth))
	case e.ElType == "widget" || e.WidgetType != "":
		return elHideOn(e.Settings, m.widget(e, depth))
	}
	return m.elements(e.Elements, depth) // a column or an unknown wrapper: its content only
}

// spill keeps the text of elements the node budget has no room for.
func (m *elMapper) spill(els []elElement) {
	for _, e := range els {
		if e.ElType == "widget" || e.WidgetType != "" {
			m.drop(widgetName(e.WidgetType))
			if t := m.text(e); t != "" {
				m.overflow = append(m.overflow, t)
			}
		}
		m.spill(e.Elements)
	}
}

func (m *elMapper) flushOverflow() []*builder.Node {
	if len(m.overflow) == 0 {
		return nil
	}
	return m.rich(strings.Join(m.overflow, "\n"), m.ids.take("el-", "overflow"))
}

// columnContents flattens columns: their children, other elements as they are.
func columnContents(els []elElement) []elElement {
	var out []elElement
	for _, e := range els {
		if e.ElType == "column" {
			out = append(out, e.Elements...)
		} else {
			out = append(out, e)
		}
	}
	return out
}

func (m *elMapper) section(e elElement, depth int) []*builder.Node {
	if depth >= builder.MaxDepth {
		return m.elements(columnContents(e.Elements), depth)
	}
	id := m.ids.take("el-", e.ID)
	var cols []elElement
	for _, k := range e.Elements {
		if k.ElType == "column" {
			cols = append(cols, k)
		}
	}
	var kids []*builder.Node
	switch {
	case len(cols) == len(e.Elements) && len(cols) >= 2 && len(cols) <= elMaxColumns && fits(depth+1, 3):
		kids = []*builder.Node{m.columns(id+"-cols", nil, cols, depth+1)}
	default:
		if len(cols) > elMaxColumns {
			m.note("a section with more than 6 columns was stacked")
		}
		kids = m.elements(columnContents(e.Elements), depth+1)
	}
	if len(kids) == 0 {
		return nil
	}
	n := m.mk(id, "container", map[string]any{"tag": "section"}, m.styles(e.Settings), kids...)
	if depth == 1 && elBoxed(e) {
		m.box(n, depth)
	}
	return []*builder.Node{n}
}

func (m *elMapper) container(e elElement, depth int) []*builder.Node {
	if depth >= builder.MaxDepth {
		return m.elements(e.Elements, depth)
	}
	id := m.ids.take("el-", e.ID)
	row := setStr(e.Settings, "flex_direction") == "row"
	if row && len(e.Elements) >= 2 && len(e.Elements) <= elMaxColumns && fits(depth, 3) && allContainers(e.Elements) {
		n := m.columns(id, m.styles(e.Settings), e.Elements, depth)
		if depth == 1 && elBoxed(e) {
			m.box(n, depth)
		}
		return []*builder.Node{n}
	}
	kids := m.elements(e.Elements, depth+1)
	if len(kids) == 0 {
		return nil
	}
	st := m.styles(e.Settings)
	if st == nil {
		st = map[string]map[string]string{}
	}
	if st["base"] == nil {
		st["base"] = map[string]string{}
	}
	st["base"]["dir"] = "column"
	if row {
		st["base"]["dir"] = "row"
		elRowOnPhones(e, st)
		elShrinkImages(kids)
	}
	n := m.mk(id, "container", map[string]any{"layout": "flex"}, st, kids...)
	if depth == 1 && elBoxed(e) {
		m.box(n, depth)
	}
	return []*builder.Node{n}
}

func allContainers(els []elElement) bool {
	for _, e := range els {
		if e.ElType != "container" && e.ElType != "column" {
			return false
		}
	}
	return true
}

// columns builds a columns node (at depth) over cols (2..6 elements whose
// children are the cell contents), with gtc from their widths.
func (m *elMapper) columns(id string, st map[string]map[string]string, cols []elElement, depth int) *builder.Node {
	if st == nil {
		st = map[string]map[string]string{}
	}
	if st["base"] == nil {
		st["base"] = map[string]string{}
	}
	st["base"]["gtc"] = columnsGTC(cols)
	st["base"]["gap"] = "space-4"
	if st["sm"] == nil {
		st["sm"] = map[string]string{}
	}
	st["sm"]["gtc"] = "1fr"
	cells := make([]*builder.Node, 0, len(cols))
	for _, c := range cols {
		cid := m.ids.take("el-", c.ID)
		kids := m.elements(c.Elements, depth+2)
		cells = append(cells, elHideOn(c.Settings, []*builder.Node{m.mk(cid, "container", map[string]any{"tag": "div"}, m.styles(c.Settings), kids...)})...)
	}
	return m.mk(id, "columns", map[string]any{"count": len(cols)}, st, cells...)
}

// columnsGTC scales column widths (percent) to 1..12 fr and divides out the common factor.
func columnsGTC(cols []elElement) string {
	sizes := make([]float64, len(cols))
	total := 0.0
	for i, c := range cols {
		s := setNum(c.Settings, "_inline_size") // a width the owner dragged
		if s <= 0 {
			s = setNum(c.Settings, "_column_size")
		}
		if s <= 0 {
			s = setNum(setObj(c.Settings, "width"), "size")
		}
		if s <= 0 {
			total = 0
			break
		}
		sizes[i] = s
		total += s
	}
	fr := make([]int, len(cols))
	g := 0
	for i := range cols {
		fr[i] = 1
		if total > 0 {
			fr[i] = int(sizes[i]/total*elFrTotal + .5)
			if fr[i] < 1 {
				fr[i] = 1
			}
			if fr[i] > elFrTotal {
				fr[i] = elFrTotal
			}
		}
		g = gcd(g, fr[i])
	}
	parts := make([]string, len(cols))
	for i := range cols {
		parts[i] = strconv.Itoa(fr[i]/g) + "fr"
	}
	return strings.Join(parts, " ")
}

// styles maps background colour/image and padding (base, tablet, mobile) to a style spec.
func (m *elMapper) styles(set map[string]any) map[string]map[string]string {
	out := map[string]map[string]string{}
	put := func(bp, k, v string) {
		if v == "" {
			return
		}
		if out[bp] == nil {
			out[bp] = map[string]string{}
		}
		out[bp][k] = v
	}
	if bt := setStr(set, "background_background"); bt == "" || bt == "classic" {
		bg := globalColorToken(set, "background_color")
		if bg == "" {
			bg = snapColor(setStr(set, "background_color"), m.env.palette)
		}
		put("base", "bg", bg)
		if u := setStr(setObj(set, "background_image"), "url"); u != "" {
			if p := m.src(u); elMediaRe().MatchString(p) {
				put("base", "bgimg", p)
				put("base", "bgsize", "cover")
				put("base", "bgpos", "center")
			}
		}
	}
	for _, bp := range []struct{ name, suffix string }{{"base", ""}, {"md", "_tablet"}, {"sm", "_mobile"}} {
		pad := setObj(set, "padding"+bp.suffix)
		for side, key := range map[string]string{"top": "pt", "right": "pr", "bottom": "pb", "left": "pl"} {
			raw := setStr(pad, side)
			if raw == "" {
				continue
			}
			px, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				continue
			}
			switch setStr(pad, "unit") {
			case "", "px":
			case "em", "rem":
				px *= 16
			default:
				continue
			}
			put(bp.name, key, snapSpace(px))
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// textColour gives nodes the text colour an Elementor setting holds (a heading's
// title_color, a text's text_color): a palette token for a global colour, else
// the colour itself. White text over a section's photo stayed the theme's dark
// text colour.
func (m *elMapper) textColour(nodes []*builder.Node, s map[string]any, key string) {
	c := globalColorToken(s, key)
	if c == "" {
		c = snapColor(setStr(s, key), m.env.palette)
	}
	if c == "" {
		return
	}
	for _, n := range nodes {
		if n.S == nil {
			n.S = map[string]map[string]string{}
		}
		if n.S["base"] == nil {
			n.S["base"] = map[string]string{}
		}
		n.S["base"]["color"] = c
	}
}

// globalColorToken reads a "globals/colors?id=primary" reference of a setting.
func globalColorToken(set map[string]any, key string) string {
	ref := setStr(setObj(set, "__globals__"), key)
	_, id, ok := strings.Cut(ref, "id=")
	if !ok {
		return ""
	}
	switch id {
	case "primary", "text", "accent":
		return id
	}
	return ""
}

func (m *elMapper) widget(e elElement, depth int) []*builder.Node {
	id := m.ids.take("el-", e.ID)
	s := e.Settings
	var nodes []*builder.Node
	ok := true
	switch e.WidgetType {
	case "heading":
		nodes = m.heading(id, s)
		m.textColour(nodes, s, "title_color")
	case "text-editor":
		h := setStr(s, "editor")
		if h == "" {
			h = setStr(s, "_html")
		}
		nodes = m.rich(h, id)
		if st := alignStyle(s, "ta", elTextAlign); st != nil {
			for _, n := range nodes {
				n.S = st
			}
		}
		m.textColour(nodes, s, "text_color")
	case "image":
		nodes = m.imageNode(id, setObj(s, "image"), setStr(setObj(s, "link"), "url"))
		if st := elImageBox(s); st != nil && len(nodes) == 1 {
			nodes[0].S = st
		}
		if c := html.UnescapeString(strings.TrimSpace(stripTags(setStr(s, "caption")))); setStr(s, "caption_source") == "custom" && c != "" && !over(c, elMaxCaption) && len(nodes) == 1 {
			nodes[0].P["caption"] = c
		}
	case "button":
		nodes = m.button(id, setStr(s, "text"), setObj(s, "link"))
		if st := alignStyle(s, "as", elSelfAlign); st != nil && len(nodes) == 1 {
			nodes[0].S = st
		}
	case "icon-list":
		nodes = m.iconList(id, s)
	case "shortcode":
		if strings.TrimSpace(setStr(s, "_html")) != "" {
			ok = false // the live page shows what the shortcode printed
			break
		}
		return m.shortcode(id, setStr(s, "shortcode"))
	case "divider":
		nodes = []*builder.Node{m.mk(id, "divider", nil, nil)}
	case "spacer":
		nodes = m.spacer(id, s)
	case "video":
		var native bool
		if nodes, native = m.video(id, s); !native {
			return nodes // link text of a video the builder cannot play, listed as dropped
		}
	case "image-gallery":
		nodes, ok = m.gallery(id, s, depth)
	case "image-carousel":
		nodes, ok = m.pictures(id, setList(s, "carousel"), elPictureColumns(s, "slides_to_show", [3]int{3, 2, 1}, [3]int{3, 2, 2}), depth)
	case "gallery":
		nodes, ok = m.galleries(id, s, depth)
	case "testimonial":
		nodes, ok = m.testimonial(id, s, depth)
	case "accordion", "toggle":
		nodes, ok = m.items(id, s, depth, "accordion", "accorditem", "title", elMaxLine)
	case "tabs":
		nodes, ok = m.items(id, s, depth, "tabs", "tabpanel", "label", elMaxTabLabel)
	case "call-to-action":
		nodes, ok = m.card(id, s, depth, "title", "description", "", setObj(s, "link"), setStr(s, "button"))
	case "icon-box":
		nodes, ok = m.card(id, s, depth, "title_text", "description_text", "", setObj(s, "link"), "")
	case "image-box":
		nodes, ok = m.card(id, s, depth, "title_text", "description_text", "image", setObj(s, "link"), "")
	case "counter":
		nodes, ok = m.counter(id, s)
	case "form":
		return m.form(e, id)
	case "nested-accordion":
		nodes, ok = m.nested(id, e, depth, "items", "item_title", "accordion", "accorditem", "title", elMaxLine)
	case "nested-tabs":
		nodes, ok = m.nested(id, e, depth, "tabs", "tab_title", "tabs", "tabpanel", "label", elMaxTabLabel)
	case "e-heading", "e-paragraph", "e-button", "e-image":
		nodes = m.atomic(id, e)
	case "e-component":
		m.drop(widgetName(e.WidgetType))
		return m.rich(elOverrides(s), id)
	default:
		ok = false
	}
	if ok && len(nodes) == 0 && strings.TrimSpace(setStr(s, "_html")) != "" {
		ok = false // the markup could not be read into settings: keep the rendered HTML
	}
	if !ok {
		m.drop(widgetName(e.WidgetType))
		out := m.rich(m.text(e), id)
		// nested widgets (nested tabs, accordion, carousel, mega menu) hold their content in child containers
		return append(out, m.elements(e.Elements, depth)...)
	}
	if len(nodes) > 0 {
		m.mapped++
	}
	return nodes
}

// widgetName is the report name of a widget without a native node.
func widgetName(t string) string {
	switch {
	case t == "posts" || t == "archive-posts" || t == "loop-grid":
		return "posts loop"
	case t == "slides" || t == "media-carousel" || strings.HasSuffix(t, "-carousel"):
		return "slider"
	case strings.Contains(t, "popup"):
		return "popup"
	case t == "":
		return "widget"
	}
	return strings.ReplaceAll(t, "-", " ")
}

// text is the text of a widget without a native node: the rendered HTML when
// the HTML route kept it, else the D8 harvest of its settings.
func (m *elMapper) text(e elElement) string {
	if h, ok := e.Settings["_html"].(string); ok && strings.TrimSpace(h) != "" {
		return h
	}
	set := e.Settings
	if e.WidgetType == "nested-carousel" { // the slides' names show in the editor only
		set = maps.Clone(set)
		delete(set, "carousel_items")
	}
	var parts []string
	harvestText(set, &parts)
	parts = slices.DeleteFunc(parts, func(p string) bool {
		return slices.Contains(elDefaultTexts, html.UnescapeString(plainText(p)))
	})
	return strings.Join(parts, "\n")
}

// elTextKeys are the words that, as a "_"-separated part of a setting name, mark visitor-facing visitor-facing text.
var elTextKeys = []string{
	"title", "heading", "text", "content", "description", "editor", "html", "label", "caption", "name",
	"quote", "price", "subtitle", "excerpt", "message", "placeholder", "button", "period", "badge",
	"bio", "address", "info", "job", "shortcode",
}

// textKey reports whether a setting key names visitor-facing text rather than a switch or an enum.
func textKey(k string) bool {
	k = strings.ToLower(k)
	for _, part := range strings.Split(k, "_") {
		if slices.Contains(elTextKeys, part) {
			return true
		}
	}
	return false
}

// elSwitchValues are the values of Elementor on/off settings, which are never visitor-facing text.
var elSwitchValues = []string{"yes", "no", "on", "off", "true", "false", "show", "hide", "none", "default", "inherit"}

// slugLike reports a pure toggle value ("yes", "hide"): a switch, not text.
func slugLike(s string) bool { return slices.Contains(elSwitchValues, s) }

// harvestText collects the strings under content-like keys (textKey), in key
// order, skipping "_" keys, styling keys and slug-like values; plain strings
// become escaped paragraphs.
func harvestText(v any, out *[]string) { harvestKey(v, out, false) }

func harvestKey(v any, out *[]string, text bool) {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			if !skipTextKey(k) {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			harvestKey(t[k], out, textKey(k))
		}
	case []any:
		for _, x := range t {
			harvestKey(x, out, text)
		}
	case string:
		s := strings.TrimSpace(t)
		if !text || s == "" || strings.IndexFunc(s, unicode.IsLetter) < 0 || slugLike(s) || elAddressRe().MatchString(s) {
			return
		}
		if strings.Contains(s, "<") {
			*out = append(*out, s)
		} else {
			*out = append(*out, "<p>"+html.EscapeString(s)+"</p>")
		}
	}
}

func skipTextKey(k string) bool {
	k = strings.ToLower(k)
	if strings.HasPrefix(k, "_") || k == "id" || strings.HasSuffix(k, "_id") {
		return true
	}
	if slices.Contains(elEditorKeys, k) {
		return true
	}
	for _, p := range elSkipKeyParts {
		if strings.Contains(k, p) {
			return true
		}
	}
	return false
}

// rich makes richtext node(s) from html (link rewrite applied), split at block
// boundaries over layoutMaxRichText.
func (m *elMapper) rich(h, id string) []*builder.Node {
	h = alignClassesIn(h)
	if m.env.rewrite != nil {
		h = m.env.rewrite(h)
	}
	h = strings.TrimSpace(h)
	var out []*builder.Node
	for h != "" {
		part, rest := splitRich(h)
		nid := id
		if len(out) > 0 {
			nid = m.sub(id, "r")
		}
		out = append(out, m.mk(nid, "richtext", map[string]any{"html": part}, nil))
		h = rest
	}
	return out
}

// splitRich cuts s at the last block close under layoutMaxRichText (else the
// last tag end, else a rune boundary).
func splitRich(s string) (string, string) {
	if len(s) <= layoutMaxRichText {
		return s, ""
	}
	cut := layoutMaxRichText
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	win := asciiLower(s[:cut])
	best := 0
	for _, t := range elBlockClosers {
		if i := strings.LastIndex(win, t); i >= 0 && i+len(t) > best {
			best = i + len(t)
		}
	}
	if best < cut/2 {
		if i := strings.LastIndexByte(win, '>'); i+1 > best {
			best = i + 1
		}
	}
	if best <= 0 {
		best = cut
	}
	return s[:best], s[best:]
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func (m *elMapper) heading(id string, s map[string]any) []*builder.Node {
	title := setStr(s, "title")
	if title == "" {
		return nil
	}
	level := headingLevel(setStr(s, "header_size"), 2)
	if len(title) > elMaxHeading {
		l := strconv.Itoa(level)
		return m.rich("<h"+l+">"+title+"</h"+l+">", id)
	}
	return []*builder.Node{m.mk(id, "heading", headingProps(title, level), alignStyle(s, "ta", elTextAlign))}
}

// setLabel is a title of the settings as plain text. Elementor prints it as
// HTML, so the data may hold "&amp;", while a builder text is escaped when it
// is shown.
func setLabel(set map[string]any, key string) string { return html.UnescapeString(setStr(set, key)) }

func headingProps(title string, level int) map[string]any {
	if strings.Contains(title, "<") {
		return map[string]any{"html": title, "level": level}
	}
	return map[string]any{"text": html.UnescapeString(title), "level": level}
}

func headingLevel(tag string, def int) int {
	if len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6' {
		return int(tag[1] - '0')
	}
	return def
}

// href returns raw when it is a link the builder keeps (http(s), mailto, tel,
// root-relative, fragment), run through the link rewrite, else "".
func (m *elMapper) href(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > elMaxHref {
		return ""
	}
	l := strings.ToLower(raw)
	if !(strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "mailto:") ||
		strings.HasPrefix(l, "tel:") || strings.HasPrefix(l, "/") || strings.HasPrefix(l, "#")) {
		return ""
	}
	if m.env.rewrite == nil {
		return raw
	}
	z := xhtml.NewTokenizer(strings.NewReader(m.env.rewrite(`<a href="` + html.EscapeString(raw) + `">x</a>`)))
	for z.Next() != xhtml.ErrorToken {
		if t := z.Token(); t.Type == xhtml.StartTagToken && t.Data == "a" {
			for _, a := range t.Attr {
				if a.Key == "href" && len(a.Val) <= elMaxHref {
					return a.Val
				}
			}
		}
	}
	return raw
}

// media imports a file of the old site (wp-content or wp-includes, as the body
// rewriter does) and returns its media path; other URLs are never fetched.
func (m *elMapper) media(raw string) string {
	u, err := url.Parse(raw)
	if m.env.media == nil || err != nil || !IsWPContent(u.Path) {
		return ""
	}
	return m.env.media(raw)
}

// src is the imported media path of an image URL, else the URL as it was.
func (m *elMapper) src(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if p := m.media(raw); p != "" {
		raw = p
	} else if u, err := url.Parse(raw); m.env.media != nil && err == nil && IsWPContent(u.Path) {
		m.missing++ // nothing may point back into a WordPress tree: the image is left out
		return ""
	}
	if len(raw) > elMaxHref {
		return ""
	}
	return raw
}

func (m *elMapper) imageNode(id string, img map[string]any, link string) []*builder.Node {
	src := m.src(setStr(img, "url"))
	if src == "" {
		return nil
	}
	p := map[string]any{"src": src}
	if alt := setStr(img, "alt"); alt != "" && !over(alt, 2000) {
		p["alt"] = alt
	}
	if h := m.href(link); h != "" {
		p["href"] = h
	}
	return []*builder.Node{m.mk(id, "image", p, nil)}
}

// elImageWidths are the widths of WordPress's default image sizes: medium and
// large fit in a square of that side, thumbnail is cropped to one.
var elImageWidths = map[string]float64{"thumbnail": 150, "medium": 300, "medium_large": 768, "large": 1024}

// elImageBox keeps an image the owner set to a size smaller than its column
// (image_size "medium", say) at that width, at most the column's, placed as
// Elementor places it: centred unless aligned left or right. Over the site's
// address the width is the one the page rendered (_rendered_width). A full
// size image gets no style.
func elImageBox(s map[string]any) map[string]map[string]string {
	w := elImageWidths[setStr(s, "image_size")]
	if setStr(s, "image_size") == "custom" {
		w = setNum(setObj(s, "image_custom_dimension"), "width")
	}
	if r := setNum(s, "_rendered_width"); r > 0 {
		w = r
	}
	if w < 1 || w > 4000 {
		return nil
	}
	// width, not max-width: the image keeps the builder's max-width:100%, so a
	// Large picture is never wider than its column or a phone.
	base := map[string]string{"w": strconv.Itoa(int(w)) + "px"}
	align := setStr(s, "align")
	if align == "" {
		align = "center" // the image widget's default
	}
	if a := elSelfAlign(align); a == "center" || a == "end" {
		base["as"] = a
	}
	return map[string]map[string]string{"base": base}
}

func (m *elMapper) button(id, text string, link map[string]any) []*builder.Node {
	if text == "" {
		return nil
	}
	p := map[string]any{"text": html.UnescapeString(text)}
	if h := m.href(setStr(link, "url")); h != "" {
		p["href"] = h
		if v := setStr(link, "is_external"); v == "on" || v == "true" || v == "1" {
			p["target"] = "_blank"
		}
	}
	return []*builder.Node{m.mk(id, "button", p, nil)}
}

// iconList maps an icon list. The list kind holds one icon for every item and
// no links: a list without links keeps its icon when every item shows the same
// one and it has a match in the list's icon set. A list with a link on any
// item becomes rich text, a plain list whose items keep their links. Icons that
// cannot be shown are counted for the page's note.
func (m *elMapper) iconList(id string, s map[string]any) []*builder.Node {
	type item struct {
		text, href string
		blank      bool
	}
	var items []item
	var texts []string
	icons := map[string]bool{} // the matched icon of each item, "" when none matches
	anyIcon, linked := false, false
	for _, it := range setList(s, "icon_list") {
		t := setStr(it, "text")
		if strings.Contains(t, "<") {
			t = plainText(t)
		} else {
			t = html.UnescapeString(t)
		}
		if t = strings.Join(strings.Fields(t), " "); t == "" {
			continue
		}
		raw, has := elIconValue(it)
		anyIcon = anyIcon || has
		icons[elIconName(raw)] = true
		link := setObj(it, "link")
		i := item{text: t, href: strings.TrimSpace(setStr(link, "url"))}
		if v := setStr(link, "is_external"); v == "on" || v == "true" || v == "1" {
			i.blank = true
		}
		linked = linked || i.href != ""
		items = append(items, i)
		texts = append(texts, t)
	}
	if len(items) == 0 {
		return nil
	}
	icon := ""
	if len(icons) == 1 && !linked {
		for k := range icons {
			icon = k
		}
	}
	if anyIcon && icon == "" {
		m.bullets++
	}
	joined := strings.Join(texts, "\n")
	if !linked && len(joined) <= 20000 {
		p := map[string]any{"items": joined}
		if icon != "" {
			p["icon"] = icon
		}
		return []*builder.Node{m.mk(id, "list", p, nil)}
	}
	if !linked {
		return m.rich(harvestHTML(texts), id)
	}
	var b strings.Builder
	b.WriteString("<ul>")
	for _, i := range items {
		b.WriteString("<li>")
		if i.href != "" && len(i.href) <= elMaxHref {
			b.WriteString(`<a href="` + html.EscapeString(i.href) + `"`)
			if i.blank {
				b.WriteString(` target="_blank" rel="noopener"`)
			}
			b.WriteString(">" + html.EscapeString(i.text) + "</a>")
		} else {
			b.WriteString(html.EscapeString(i.text))
		}
		b.WriteString("</li>")
	}
	b.WriteString("</ul>")
	return m.rich(b.String(), id)
}

// elIconValue is an icon list item's icon ("fas fa-check"); has is false when
// the item shows none. An uploaded SVG has no class: it counts as an icon with
// no match.
func elIconValue(it map[string]any) (string, bool) {
	if ic := setObj(it, "selected_icon"); ic != nil {
		switch v := ic["value"].(type) {
		case string:
			return strings.TrimSpace(v), strings.TrimSpace(v) != ""
		case map[string]any:
			return "", setStr(v, "url") != ""
		}
		return "", false
	}
	v := setStr(it, "icon") // Elementor before 2.6
	return v, v != ""
}

// elIconName is the list widget's icon for a Font Awesome class list, "" when
// it has no close match.
func elIconName(v string) string {
	for _, c := range strings.Fields(v) {
		if name, ok := strings.CutPrefix(c, "fa-"); ok {
			if n, ok := elIconNames[name]; ok {
				return n
			}
		}
	}
	return ""
}

// elIconNames maps Font Awesome names to the icons of the list widget
// (render/widgets/icon/icons.json).
var elIconNames = map[string]string{
	"check": "check", "check-circle": "check-circle", "check-double": "check",
	"arrow-right": "arrow-right", "long-arrow-alt-right": "arrow-right", "arrow-circle-right": "arrow-right", "arrow-alt-circle-right": "arrow-right",
	"chevron-right": "chevron-right", "angle-right": "chevron-right", "angle-double-right": "chevron-right", "caret-right": "chevron-right", "chevron-circle-right": "chevron-right",
	"calendar": "calendar", "calendar-alt": "calendar", "calendar-check": "calendar", "calendar-day": "calendar",
	"clock": "clock", "cloud": "cloud", "code": "code", "download": "download",
	"external-link-alt": "external", "external-link": "external",
	"globe": "globe", "globe-americas": "globe", "globe-europe": "globe", "globe-asia": "globe",
	"question-circle": "help", "question": "help", "home": "home", "house": "home",
	"info": "info", "info-circle": "info", "key": "key", "link": "link", "lock": "lock",
	"envelope": "mail", "envelope-open": "mail", "search": "search", "shield-alt": "shield-check",
	"user": "user", "user-alt": "user", "user-circle": "user",
	"exclamation-triangle": "alert", "exclamation-circle": "alert-circle",
}

func harvestHTML(items []string) string {
	var b strings.Builder
	for _, it := range items {
		b.WriteString("<p>" + html.EscapeString(it) + "</p>")
	}
	return b.String()
}

func (m *elMapper) spacer(id string, s map[string]any) []*builder.Node {
	px := float64(elDefaultSpace)
	if sp := setObj(s, "space"); sp != nil {
		if v := setNum(sp, "size"); v > 0 {
			px = v
			if u := setStr(sp, "unit"); u == "em" || u == "rem" {
				px *= 16
			} else if u != "" && u != "px" {
				px = elDefaultSpace
			}
		}
	}
	if px > layoutMaxPx {
		px = layoutMaxPx
	}
	h := strconv.FormatFloat(px, 'f', -1, 64) + "px"
	return []*builder.Node{m.mk(id, "spacer", nil, map[string]map[string]string{"base": {"h": h}})}
}

// video maps YouTube/Vimeo; native is false when only a link could be kept.
func (m *elMapper) video(id string, s map[string]any) (nodes []*builder.Node, native bool) {
	var raw string
	for _, k := range []string{"youtube_url", "vimeo_url"} {
		if u := setStr(s, k); u != "" && (youtubeRe().MatchString(u) || vimeoRe().MatchString(u)) && len(u) <= elMaxHref {
			return []*builder.Node{m.mk(id, "video", map[string]any{"url": u}, nil)}, true
		}
	}
	for _, k := range []string{"youtube_url", "vimeo_url", "dailymotion_url", "external_url"} {
		if raw = setStr(s, k); raw != "" {
			break
		}
	}
	if raw == "" {
		raw = setStr(setObj(s, "hosted_url"), "url")
	}
	m.drop("video")
	if h := m.href(raw); h != "" {
		e := html.EscapeString(h)
		return m.rich(`<p><a href="`+e+`">`+e+`</a></p>`, id), false
	}
	return nil, false
}

func (m *elMapper) gallery(id string, s map[string]any, depth int) ([]*builder.Node, bool) {
	if !fits(depth, 2) {
		return nil, false
	}
	list := setList(s, "wp_gallery") // Elementor's own Basic Gallery
	if len(list) == 0 {
		list = setList(s, "gallery")
	}
	if len(list) == 0 {
		return nil, false // not mapped: the report names the widget
	}
	return m.pictures(id, list, nil, depth)
}

// pictures is a gallery of the pictures in list; st sets its columns.
func (m *elMapper) pictures(id string, list []map[string]any, st map[string]map[string]string, depth int) ([]*builder.Node, bool) {
	if !fits(depth, 2) {
		return nil, false
	}
	var kids []*builder.Node
	for _, g := range list {
		if m.full() {
			break
		}
		kids = append(kids, m.imageNode(m.sub(id, "i"), g, "")...)
	}
	if len(kids) == 0 {
		return nil, true
	}
	return []*builder.Node{m.mk(id, "gallery", nil, st, kids...)}, true
}

// galleries is Elementor Pro's gallery: one set of pictures, or several sets
// that each have a title.
func (m *elMapper) galleries(id string, s map[string]any, depth int) ([]*builder.Node, bool) {
	st := elPictureColumns(s, "columns", [3]int{4, 2, 1}, [3]int{1, 1, 1})
	if setStr(s, "gallery_type") != "multiple" {
		return m.pictures(id, setList(s, "gallery"), st, depth)
	}
	var out []*builder.Node
	for _, g := range setList(s, "galleries") {
		nodes, ok := m.pictures(m.sub(id, "g"), setList(g, "multiple_gallery"), st, depth)
		if !ok {
			return nil, false
		}
		if t := plainText(setStr(g, "gallery_title")); t != "" && len(nodes) > 0 {
			out = append(out, m.mk(m.sub(id, "t"), "heading", headingProps(t, 3), nil))
		}
		out = append(out, nodes...)
	}
	return out, true
}

// elPictureColumns is the number of pictures side by side on desktop, tablet
// and phone: the setting, else Elementor's default, at least least and at most
// the six a grid has room for. A slideshow of one picture at a time would
// otherwise become a column of full-size pictures.
func elPictureColumns(s map[string]any, key string, def, least [3]int) map[string]map[string]string {
	st := map[string]map[string]string{}
	for i, bp := range []struct{ name, suffix string }{{"base", ""}, {"md", "_tablet"}, {"sm", "_mobile"}} {
		n := def[i]
		if v := int(setNum(s, key+bp.suffix)); v > 0 {
			n = v
		}
		n = min(max(n, least[i]), 6)
		st[bp.name] = map[string]string{"gtc": strings.TrimSuffix(strings.Repeat("1fr ", n), " ")}
	}
	return st
}

func (m *elMapper) testimonial(id string, s map[string]any, depth int) ([]*builder.Node, bool) {
	text := setLabel(s, "testimonial_content")
	if strings.Contains(setStr(s, "testimonial_content"), "<") {
		text = plainText(setStr(s, "testimonial_content"))
	}
	name, job := setLabel(s, "testimonial_name"), setLabel(s, "testimonial_job")
	if text == "" || over(text, elMaxQuote) || over(name, elMaxLine) || over(job, elMaxLine) {
		return nil, false
	}
	p := map[string]any{"text": text}
	if name != "" {
		p["cite"] = name
	}
	if job != "" {
		p["role"] = job
	}
	if fits(depth, 2) {
		if img := m.imageNode(m.sub(id, "p"), setObj(s, "testimonial_image"), ""); len(img) > 0 {
			q := m.mk(m.sub(id, "q"), "quote", p, nil)
			return []*builder.Node{m.mk(id, "container", map[string]any{"tag": "div"}, nil, img[0], q)}, true
		}
	}
	return []*builder.Node{m.mk(id, "quote", p, nil)}, true
}

// items maps accordion/toggle/tabs: root > item (title key) > richtext body.
func (m *elMapper) items(id string, s map[string]any, depth int, root, item, titleProp string, maxTitle int) ([]*builder.Node, bool) {
	if !fits(depth, 3) {
		return nil, false
	}
	var kids []*builder.Node
	for _, it := range setList(s, "tabs") {
		title, body := setLabel(it, "tab_title"), setStr(it, "tab_content")
		if m.full() {
			m.overflow = append(m.overflow, "<p>"+html.EscapeString(title)+"</p>", body)
			continue
		}
		short := title
		if over(title, maxTitle) {
			short = string([]rune(title)[:maxTitle])
			body = "<p>" + html.EscapeString(title) + "</p>" + body
		}
		iid := m.sub(id, "i")
		var content []*builder.Node
		if strings.TrimSpace(body) != "" {
			content = m.rich(body, m.sub(iid, "t"))
		}
		p := map[string]any{}
		if short != "" {
			p[titleProp] = short
		}
		kids = append(kids, m.mk(iid, item, p, nil, content...))
	}
	if len(kids) == 0 {
		return nil, true
	}
	return []*builder.Node{m.mk(id, root, nil, nil, kids...)}, true
}

// card maps call-to-action, icon-box and image-box: container > [image] heading richtext [button].
func (m *elMapper) card(id string, s map[string]any, depth int, titleKey, descKey, imageKey string, link map[string]any, buttonText string) ([]*builder.Node, bool) {
	if !fits(depth, 2) {
		return nil, false
	}
	box := "" // the link of a box without a button is on its picture and its title
	if buttonText == "" {
		box = setStr(link, "url")
	}
	var kids []*builder.Node
	if imageKey != "" {
		kids = append(kids, m.imageNode(m.sub(id, "m"), setObj(s, imageKey), box)...)
	}
	if t := setStr(s, titleKey); t != "" {
		if h := m.href(box); h != "" && !strings.Contains(t, "<") {
			if linked := `<a href="` + html.EscapeString(h) + `">` + html.EscapeString(html.UnescapeString(t)) + `</a>`; !over(linked, elMaxHeading) {
				t = linked
			}
		}
		if over(t, elMaxHeading) {
			kids = append(kids, m.rich("<h3>"+html.EscapeString(t)+"</h3>", m.sub(id, "h"))...)
		} else {
			kids = append(kids, m.mk(m.sub(id, "h"), "heading", headingProps(t, headingLevel(setStr(s, "title_size"), 3)), nil))
		}
	}
	if d := setStr(s, descKey); d != "" {
		if !strings.Contains(d, "<") {
			d = "<p>" + html.EscapeString(html.UnescapeString(d)) + "</p>" // textarea markup (<br>, <strong>, links) goes to the sanitiser as it is
		}
		kids = append(kids, m.rich(d, m.sub(id, "t"))...)
	}
	kids = append(kids, m.button(m.sub(id, "b"), buttonText, link)...)
	if len(kids) == 0 {
		return nil, true
	}
	return []*builder.Node{m.mk(id, "container", map[string]any{"tag": "div"}, nil, kids...)}, true
}

func (m *elMapper) counter(id string, s map[string]any) ([]*builder.Node, bool) {
	value := setStr(s, "ending_number")
	prefix, suffix, title := setStr(s, "number_prefix"), setStr(s, "number_suffix"), setLabel(s, "title")
	if suffix == "" {
		suffix = setStr(s, "suffix")
	}
	if prefix == "" {
		prefix = setStr(s, "prefix")
	}
	if value == "" || over(value, elMaxStatValue) || over(prefix, elMaxStatAffix) || over(suffix, elMaxStatAffix) || over(title, elMaxLine) {
		return nil, false
	}
	p := map[string]any{"value": value}
	for k, v := range map[string]string{"prefix": prefix, "suffix": suffix, "label": title} {
		if v != "" {
			p[k] = v
		}
	}
	return []*builder.Node{m.mk(id, "stat", p, nil)}, true
}

// form maps an imported Elementor Pro form to a form node, else keeps its labels as text.
func (m *elMapper) form(e elElement, id string) []*builder.Node {
	if m.env.formSlug != nil {
		owner := firstNonEmpty(setStr(e.Settings, elTemplateOwner), m.postID)
		if slug, ok := m.env.formSlug(formKey(PluginElementor, owner+"-"+e.ID)); ok && slug != "" && len(slug) <= elMaxSlug {
			m.mapped++
			return []*builder.Node{m.mk(id, "form", map[string]any{"slug": slug}, nil)}
		}
	}
	m.drop("form")
	if h := setStr(e.Settings, "_html"); h != "" {
		return m.rich(h, id)
	}
	var parts []string
	if n := setStr(e.Settings, "form_name"); n != "" {
		parts = append(parts, n)
	}
	for _, f := range setList(e.Settings, "form_fields") {
		for _, k := range []string{"field_label", "placeholder"} {
			if v := setStr(f, k); v != "" {
				parts = append(parts, v)
			}
		}
	}
	if b := setStr(e.Settings, "button_text"); b != "" {
		parts = append(parts, b)
	}
	return m.rich(harvestHTML(parts), id)
}

// plainText is the text content of an HTML fragment, whitespace collapsed.
func plainText(s string) string {
	if !strings.Contains(s, "<") {
		return strings.Join(strings.Fields(s), " ")
	}
	var b strings.Builder
	z := xhtml.NewTokenizer(strings.NewReader(s))
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return strings.Join(strings.Fields(b.String()), " ")
		case xhtml.TextToken:
			b.Write(z.Text())
		case xhtml.StartTagToken, xhtml.EndTagToken, xhtml.SelfClosingTagToken:
			b.WriteByte(' ')
		}
	}
}

// over reports whether s is longer than max characters.
func over(s string, max int) bool { return utf8.RuneCountInString(s) > max }

func setStr(set map[string]any, key string) string {
	switch v := set[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case interface{ String() string }:
		return v.String()
	}
	return ""
}

func setNum(set map[string]any, key string) float64 {
	switch v := set[key].(type) {
	case float64:
		return v
	case int: // settings read from a rendered page (elementor-col-66)
		return float64(v)
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err == nil {
			return f
		}
	}
	return 0
}

func setObj(set map[string]any, key string) map[string]any {
	o, _ := set[key].(map[string]any)
	return o
}

func setList(set map[string]any, key string) []map[string]any {
	l, _ := set[key].([]any)
	var out []map[string]any
	for _, x := range l {
		if o, ok := x.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}
