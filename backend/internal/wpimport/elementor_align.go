package wpimport

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"hatamoto.dev/core/internal/builder"
)

// Elementor boxes the content of a section or container at the site width
// (its "Boxed" content width, the default) and aligns headings, text and
// buttons by widget settings. The layout kept neither: every imported section
// ran from one window edge to the other, while the header and the sections
// made in the builder line up at the theme's container width, and centred
// headings, text and buttons came out on the left.

// elBoxStyle is the theme container (.hm-container: the site width, centred,
// with its 1.5rem gutter) as builder styles. It needs the width: in a flex
// column, auto margins shrink a box to its content.
var elBoxStyle = map[string]string{"w": "100%", "maxw": "container", "ml": "auto", "mr": "auto", "pl": "space-6", "pr": "space-6"}

// elBoxed reports whether Elementor boxes the content of a top-level section
// or container: unless it is set to full width.
func elBoxed(e elElement) bool {
	switch e.ElType {
	case "section":
		return setStr(e.Settings, "layout") != "full_width"
	case "container":
		return setStr(e.Settings, "content_width") != "full"
	}
	return false
}

// box lines the content of a top-level node up with the header. A node with
// a background keeps it across the window and gets an inner box, when the
// extra level fits; otherwise the node itself is boxed. Padding the section
// already has wins over the gutter.
func (m *elMapper) box(n *builder.Node, depth int) {
	_, bg := n.S["base"]["bg"]
	_, img := n.S["base"]["bgimg"]
	if (bg || img) && n.T == "container" && depth+treeDepth(n.C) < builder.MaxDepth {
		inner := m.mk(m.sub(n.ID, "box"), "container", map[string]any{"tag": "div"}, map[string]map[string]string{"base": cloneStyle(elBoxStyle)}, n.C...)
		n.C = []*builder.Node{inner}
		return
	}
	if n.S == nil {
		n.S = map[string]map[string]string{}
	}
	if n.S["base"] == nil {
		n.S["base"] = map[string]string{}
	}
	for k, v := range elBoxStyle {
		if _, set := n.S["base"][k]; !set {
			n.S["base"][k] = v
		}
	}
}

// treeDepth is how many levels nodes reach below their parent.
func treeDepth(nodes []*builder.Node) int {
	d := 0
	for _, n := range nodes {
		d = max(d, 1+treeDepth(n.C))
	}
	return d
}

func cloneStyle(s map[string]string) map[string]string {
	out := make(map[string]string, len(s))
	for k, v := range s {
		out[k] = v
	}
	return out
}

// elTextAlign maps an Elementor text alignment (left/right, or start/end in
// newer versions) to the builder's text-align value.
func elTextAlign(v string) string {
	switch v {
	case "left", "start":
		return "left"
	case "center":
		return "center"
	case "right", "end":
		return "right"
	case "justify":
		return "justify"
	}
	return ""
}

// elSelfAlign maps an Elementor button alignment to the builder's align-self
// value: a button sits on the left of its column unless moved; "justify"
// stretches it across.
func elSelfAlign(v string) string {
	switch v {
	case "center":
		return "center"
	case "right", "end":
		return "end"
	case "justify":
		return "stretch"
	}
	return ""
}

// alignStyle sets key on the breakpoints Elementor's align, align_tablet and
// align_mobile settings name.
func alignStyle(set map[string]any, key string, conv func(string) string) map[string]map[string]string {
	var out map[string]map[string]string
	for _, bp := range []struct{ name, suffix string }{{"base", ""}, {"md", "_tablet"}, {"sm", "_mobile"}} {
		if v := conv(setStr(set, "align"+bp.suffix)); v != "" {
			if out == nil {
				out = map[string]map[string]string{}
			}
			out[bp.name] = map[string]string{key: v}
		}
	}
	return out
}

// elAlignClasses reads the alignment Elementor writes into the classes of a
// rendered widget (elementor-align-center, elementor-tablet-align-right,
// elementor-mobile-align-justify) into the settings the JSON route has.
func elAlignClasses(n *xhtml.Node, set map[string]any) {
	for _, c := range elClasses(n) {
		for prefix, key := range map[string]string{"elementor-align-": "align", "elementor-tablet-align-": "align_tablet", "elementor-mobile-align-": "align_mobile"} {
			if v, ok := strings.CutPrefix(c, prefix); ok && v != "" {
				set[key] = v
			}
		}
	}
}

// alignClassFromStyle gives an element whose inline style aligns its text the
// WordPress class that does the same (has-text-align-center): the rich text
// sanitiser keeps classes but drops every style attribute, so a paragraph
// centred in the classic editor or an Elementor text widget came out on the
// left. It reports whether it changed n.
func alignClassFromStyle(n *xhtml.Node) bool {
	style := strings.ToLower(attr(n, "style"))
	i := strings.Index(style, "text-align")
	if i < 0 {
		return false
	}
	v := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(style[i+len("text-align"):]), ":"))
	if j := strings.IndexAny(v, "; !"); j >= 0 {
		v = v[:j]
	}
	if v = elTextAlign(v); v == "" {
		return false
	}
	cls := "has-text-align-" + v
	if hasClassToken(n, cls) {
		return false
	}
	setAttr(n, "class", strings.TrimSpace(attr(n, "class")+" "+cls))
	return true
}

func hasClassToken(n *xhtml.Node, tok string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == tok {
			return true
		}
	}
	return false
}

// alignClassesIn runs alignClassFromStyle over an HTML fragment; the fragment
// comes back unchanged (byte for byte) when nothing in it is aligned by style.
func alignClassesIn(h string) string {
	if !strings.Contains(strings.ToLower(h), "text-align") {
		return h
	}
	ctx := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Body, Data: "body"}
	nodes, err := xhtml.ParseFragment(strings.NewReader(h), ctx)
	if err != nil {
		return h
	}
	changed := false
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && alignClassFromStyle(n) {
			changed = true
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	if !changed {
		return h
	}
	var b strings.Builder
	for _, n := range nodes {
		_ = xhtml.Render(&b, n)
	}
	return b.String()
}

// Over REST the import reads the rendered page, whose markup does not say
// which way a container lays out its children or how a heading is aligned:
// Elementor writes both into the page's own stylesheet
// (uploads/elementor/css/post-<id>.css). Without it every row of containers
// was stacked into one column.

// elementorCSSMax caps one page stylesheet.
const elementorCSSMax = 1 << 20

var elCSSRuleRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`\.elementor-element-([0-9a-f]{6,8})\s*\{([^{}]*)\}`)
})

// elementorPostCSS reads the stylesheet of every Elementor page over REST into
// Item.ElementorCSS. A page without one, or one that cannot be read, keeps its
// approximated layout.
func (s *RESTSource) elementorPostCSS(ctx context.Context, d *Dump) {
	base := uploadsBase(d)
	if base == "" {
		return
	}
	for i := range d.Items {
		it := &d.Items[i]
		if it.Type != "page" || !strings.Contains(it.Content, "data-element_type") || !slices.Contains(DetectBuilders(it.Content), "Elementor") {
			continue
		}
		if _, err := strconv.Atoi(it.ID); err != nil {
			continue
		}
		if body, _, err := s.c.Do(ctx, base+"/elementor/css/post-"+it.ID+".css", elementorCSSMax); err == nil {
			it.ElementorCSS = string(body)
		}
	}
}

// uploadsBase is the uploads URL of the site: from a media file's address,
// else the WordPress default under the site address.
func uploadsBase(d *Dump) string {
	for _, m := range d.Media {
		if i := strings.Index(m.URL, "/wp-content/uploads/"); i > 0 {
			return m.URL[:i+len("/wp-content/uploads")]
		}
	}
	if d.Site.URL == "" {
		return ""
	}
	return strings.TrimRight(d.Site.URL, "/") + "/wp-content/uploads"
}

// applyElementorCSS gives the elements read from rendered HTML what their
// page stylesheet says outside any media query: a container's flex direction
// and a heading's or text's alignment. Column and container widths sit in the
// stylesheet's "@media(min-width:768px)" block (the screens wider than a
// phone): a column's width, which the column class only gives as the
// section's default split (elementor-col-50 for a column dragged to 70%), and
// a container's --width.
func applyElementorCSS(els []elElement, css string) {
	if css == "" {
		return
	}
	decls := map[string]string{}
	bgs := map[string]string{} // background rules of sections, columns and containers
	wide := map[string]string{}
	depth := 0
	last := 0
	for i := 0; i < len(css); i++ {
		switch css[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				rule := css[last : i+1]
				into := decls
				if head := strings.TrimSpace(rule); strings.HasPrefix(head, "@") {
					into = nil
					if elWideMediaRe().MatchString(head) {
						into = wide
					}
				}
				if into != nil {
					for _, m := range elCSSRuleRe().FindAllStringSubmatch(rule, -1) {
						into[m[1]] += ";" + m[2]
					}
					for _, m := range elCSSBgRuleRe().FindAllStringSubmatch(rule, -1) {
						bgs[m[1]] += ";" + m[2]
					}
				}
				last = i + 1
			}
		}
	}
	var walk func(es []elElement)
	walk = func(es []elElement) {
		for i := range es {
			e := &es[i]
			d := strings.ToLower(strings.ReplaceAll(decls[e.ID], " ", ""))
			if e.ElType != "widget" {
				elCSSBox(e.Settings, decls[e.ID], bgs[e.ID])
			}
			w := strings.ToLower(strings.ReplaceAll(wide[e.ID], " ", ""))
			switch {
			case e.ElType == "column":
				if pc := cssPercent(cssValue(w, "width")); pc > 0 {
					e.Settings["_inline_size"] = pc
				}
			case e.ElType == "container":
				if strings.Contains(d, "--flex-direction:row;") || strings.HasSuffix(d, "--flex-direction:row") {
					e.Settings["flex_direction"] = "row"
				}
				if pc := cssPercent(cssValue(w, "--width")); pc > 0 && setObj(e.Settings, "width") == nil {
					e.Settings["width"] = map[string]any{"unit": "%", "size": pc}
				}
			case e.ElType == "widget" && (e.WidgetType == "heading" || e.WidgetType == "text-editor" || e.WidgetType == "image"):
				if v := cssValue(d, "text-align"); elTextAlign(v) != "" && setStr(e.Settings, "align") == "" {
					e.Settings["align"] = v
				}
			}
			walk(e.Elements)
		}
	}
	walk(els)
}

// elCSSBgRuleRe is the rule Elementor writes a section's, a column's or a
// container's background into: ".elementor-element-<id>:not(.elementor-motion-effects-element-type-background), ...{background-image:url(...)}".
var elCSSBgRuleRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`\.elementor-element-([0-9a-f]{6,8}):not\(\.elementor-motion-effects-element-type-background\)[^{}]*\{([^{}]*)\}`)
})

// elCSSURLRe reads the address of a background-image: url("...") value.
var elCSSURLRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^url\(\s*["']?([^"'()\s]+)["']?\s*\)$`)
})

// elCSSBox gives a section, column or container read from rendered HTML the
// background picture and colour and the padding its page stylesheet holds, as
// the settings of an export file would: a hero kept neither its picture nor
// its height over the site's address. Settings already there win.
func elCSSBox(set map[string]any, decls, bg string) {
	if setStr(set, "background_background") == "" && setObj(set, "background_image") == nil && setStr(set, "background_color") == "" {
		img := elCSSURLRe().FindStringSubmatch(cssValue(strings.ToLower(bg), "background-image"))
		col := strings.TrimSpace(cssValue(bg, "background-color"))
		if img != nil || col != "" {
			set["background_background"] = "classic"
		}
		if img != nil {
			// the address as written (case kept): find it again in bg
			if i := strings.Index(strings.ToLower(bg), img[1]); i >= 0 {
				set["background_image"] = map[string]any{"url": bg[i : i+len(img[1])]}
			}
		}
		if col != "" {
			set["background_color"] = col
		}
	}
	if setObj(set, "padding") != nil {
		return
	}
	parts := strings.Fields(cssValue(decls, "padding"))
	if len(parts) == 0 || len(parts) > 4 {
		return
	}
	px := make([]string, 0, 4)
	for _, p := range parts {
		n, ok := strings.CutSuffix(p, "px")
		if _, err := strconv.ParseFloat(n, 64); !ok || err != nil {
			return
		}
		px = append(px, n)
	}
	for len(px) < 4 { // CSS shorthand: top right bottom left
		px = append(px, px[map[int]int{1: 0, 2: 0, 3: 1}[len(px)]])
	}
	set["padding"] = map[string]any{"unit": "px", "top": px[0], "right": px[1], "bottom": px[2], "left": px[3]}
}

// elWideMediaRe matches the head of a media block for every screen from a
// minimum width up, the block Elementor writes column widths into.
var elWideMediaRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^@media\s*\(\s*min-width\s*:\s*\d{3,4}px\s*\)\s*\{`)
})

// cssPercent is a percentage value as a number, 0 when v is not one or is
// outside 1 to 100.
func cssPercent(v string) float64 {
	n, ok := strings.CutSuffix(v, "%")
	if !ok {
		return 0
	}
	f, err := strconv.ParseFloat(n, 64)
	if err != nil || f < 1 || f > 100 {
		return 0
	}
	return f
}

// cssValue is the value of prop in a run of declarations ("" when absent).
func cssValue(decls, prop string) string {
	for _, d := range strings.Split(decls, ";") {
		if k, v, ok := strings.Cut(d, ":"); ok && strings.TrimSpace(k) == prop {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
