package wpimport

import (
	"errors"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"hatamoto.dev/core/internal/jsonx"
)

const (
	maxElementorHTMLBytes = 2 << 20 // rendered page read for the layout
	maxElementorHTMLDepth = 128     // element nesting walked
)

var errElementorHTML = errors.New("elementor html: no elementor structure found")

// elClasses returns the class tokens of n.
func elClasses(n *xhtml.Node) []string { return strings.Fields(attr(n, "class")) }

func elHas(n *xhtml.Node, class string) bool {
	if n.Type != xhtml.ElementNode {
		return false
	}
	for _, c := range elClasses(n) {
		if c == class {
			return true
		}
	}
	return false
}

// elWrapperClass reports whether a class token marks an Elementor layout wrapper.
func elWrapperClass(c string) bool {
	switch c {
	case "elementor-section", "elementor-container", "elementor-column", "elementor-widget-wrap",
		"elementor-widget", "elementor-widget-container", "elementor-element", "elementor-inner-section",
		"elementor-row", "e-con", "e-con-inner", "e-parent", "e-child":
		return true
	}
	for _, p := range []string{"elementor-widget-", "elementor-element-", "elementor-col-", "elementor-top-", "e-con-"} {
		if strings.HasPrefix(c, p) {
			return true
		}
	}
	return false
}

func elOwnClass(c string) bool {
	return strings.HasPrefix(c, "elementor") || c == "e-con" || strings.HasPrefix(c, "e-con-") ||
		c == "e-parent" || c == "e-child" || strings.HasPrefix(c, "e-flex")
}

func elIsWrapper(n *xhtml.Node) bool {
	if n.DataAtom != atom.Div && n.DataAtom != atom.Section {
		return false
	}
	for _, a := range n.Attr {
		if a.Key == "data-elementor-type" {
			return true
		}
	}
	for _, c := range elClasses(n) {
		if elWrapperClass(c) {
			return true
		}
	}
	return false
}

// elementorUnwrap removes Elementor's wrapper elements (div/section carrying
// its layout classes or the outer data-elementor-type attribute), keeping
// their children and every text node, and strips the elementor-* / e-con*
// classes and editor data attributes left on kept elements. Empty bare divs
// the unwrapping leaves behind are dropped. Input that is too large is
// returned unchanged; subtrees nested deeper than maxElementorHTMLDepth are
// left as they are.
func elementorUnwrap(s string) string {
	if len(s) > maxElementorHTMLBytes {
		return s
	}
	root := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Body, Data: "body"}
	nodes, err := xhtml.ParseFragment(strings.NewReader(s), root)
	if err != nil {
		return s
	}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	elUnwrapChildren(root, 0)
	var b strings.Builder
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if xhtml.Render(&b, c) != nil {
			return s
		}
	}
	return b.String()
}

func elUnwrapChildren(parent *xhtml.Node, depth int) {
	if depth > maxElementorHTMLDepth {
		return
	}
	var kids []*xhtml.Node
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		kids = append(kids, c)
	}
	for _, c := range kids {
		if c.Type != xhtml.ElementNode {
			continue
		}
		elUnwrapChildren(c, depth+1)
		if elIsWrapper(c) {
			for c.FirstChild != nil {
				k := c.FirstChild
				c.RemoveChild(k)
				parent.InsertBefore(k, c)
			}
			parent.RemoveChild(c)
			continue
		}
		elCleanAttrs(c)
		if c.DataAtom == atom.Div && len(c.Attr) == 0 && elBlank(c) {
			parent.RemoveChild(c)
		}
	}
}

func elCleanAttrs(n *xhtml.Node) {
	var classes []string
	for _, c := range elClasses(n) {
		if !elOwnClass(c) {
			classes = append(classes, c)
		}
	}
	out := n.Attr[:0]
	for _, a := range n.Attr {
		switch {
		case a.Key == "class":
			if len(classes) == 0 {
				continue
			}
			a.Val = strings.Join(classes, " ")
		case strings.HasPrefix(a.Key, "data-elementor"), a.Key == "data-id", a.Key == "data-element_type",
			a.Key == "data-widget_type", a.Key == "data-settings":
			continue
		}
		out = append(out, a)
	}
	n.Attr = out
}

// elBlank is true for an element holding nothing but whitespace.
func elBlank(n *xhtml.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xhtml.TextNode || strings.TrimSpace(c.Data) != "" {
			return false
		}
	}
	return true
}

// elementorFromHTML reads the rendered structure into the same tree the JSON
// route gives: .elementor-section -> section, .elementor-column -> column,
// .e-con -> container, .elementor-widget-<type> -> widget with settings
// synthesised from its rendered content (anything not understood keeps its
// inner HTML in Settings["_html"]). It fails when no Elementor structure is
// found; nesting beyond maxElementorHTMLDepth is not walked.
func elementorFromHTML(s string) ([]elElement, error) {
	if len(s) > maxElementorHTMLBytes {
		return nil, errors.New("elementor html: too large")
	}
	doc, err := xhtml.Parse(strings.NewReader(s))
	if err != nil {
		return nil, err
	}
	count := 0
	out := elCollect(doc, 0, &count)
	if len(out) == 0 {
		return nil, errElementorHTML
	}
	return out, nil
}

// elCollect finds the Elementor elements below n, looking through everything else.
func elCollect(n *xhtml.Node, depth int, count *int) []elElement {
	var out []elElement
	if depth > maxElementorHTMLDepth {
		return nil
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xhtml.ElementNode {
			continue
		}
		if *count >= maxElementorElements {
			return out
		}
		el, kind := elClassify(c)
		if kind == "" {
			out = append(out, elCollect(c, depth+1, count)...)
			continue
		}
		*count++
		if kind != "widget" {
			el.Elements = elCollect(c, depth+1, count)
		} else {
			elWidgetSettings(&el, c)
		}
		out = append(out, el)
	}
	return out
}

func elClassify(n *xhtml.Node) (elElement, string) {
	el := elElement{ID: attr(n, "data-id"), Settings: map[string]any{}}
	for _, d := range []string{"desktop", "tablet", "mobile"} {
		if elHas(n, "elementor-hidden-"+d) {
			el.Settings["hide_"+d] = "hidden-" + d
		}
	}
	switch {
	case elHas(n, "elementor-section"):
		el.ElType = "section"
		el.IsInner = elHas(n, "elementor-inner-section")
		if elHas(n, "elementor-section-full_width") {
			el.Settings["layout"] = "full_width"
		}
	case elHas(n, "elementor-column"):
		el.ElType = "column"
		for _, c := range elClasses(n) {
			if v, ok := strings.CutPrefix(c, "elementor-col-"); ok && isDigits(v) {
				el.Settings["_column_size"] = atoiSmall(v)
			}
		}
	case elHas(n, "e-con"):
		el.ElType = "container"
		el.IsInner = elHas(n, "e-child")
		el.Settings["content_width"] = "boxed"
		if elHas(n, "e-con-full") {
			el.Settings["content_width"] = "full"
		}
		el.Settings["flex_direction"] = "column"
		if strings.Contains(strings.ReplaceAll(attr(n, "style"), " ", ""), "--flex-direction:row") {
			el.Settings["flex_direction"] = "row"
		}
	case elHas(n, "elementor-widget") || elWidgetType(n) != "":
		el.ElType = "widget"
		el.WidgetType = elWidgetType(n)
		elAlignClasses(n, el.Settings)
		if el.WidgetType == "" {
			el.WidgetType = "html"
		}
	default:
		return el, ""
	}
	return el, el.ElType
}

// elWidgetType reads the type from data-widget_type ("heading.default") or
// the elementor-widget-<type> class.
func elWidgetType(n *xhtml.Node) string {
	if v := attr(n, "data-widget_type"); v != "" {
		t, _, _ := strings.Cut(v, ".")
		return t
	}
	for _, c := range elClasses(n) {
		if t, ok := strings.CutPrefix(c, "elementor-widget-"); ok && t != "wrap" && t != "container" && t != "" {
			return t
		}
	}
	return ""
}

func isDigits(s string) bool {
	if s == "" || len(s) > 3 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func atoiSmall(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}

// elWalk visits the descendants of n in document order, to the depth bound;
// f returning false stops the walk.
func elWalk(n *xhtml.Node, f func(*xhtml.Node) bool) {
	var rec func(*xhtml.Node, int) bool
	rec = func(n *xhtml.Node, depth int) bool {
		if depth > maxElementorHTMLDepth {
			return true
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == xhtml.ElementNode && !f(c) {
				return false
			}
			if !rec(c, depth+1) {
				return false
			}
		}
		return true
	}
	rec(n, 0)
}

func elFind(n *xhtml.Node, match func(*xhtml.Node) bool) *xhtml.Node {
	var found *xhtml.Node
	elWalk(n, func(c *xhtml.Node) bool {
		if match(c) {
			found = c
			return false
		}
		return true
	})
	return found
}

func elFindAll(n *xhtml.Node, match func(*xhtml.Node) bool) []*xhtml.Node {
	var out []*xhtml.Node
	elWalk(n, func(c *xhtml.Node) bool {
		if match(c) {
			out = append(out, c)
		}
		return true
	})
	return out
}

func elFindClass(n *xhtml.Node, class string) *xhtml.Node {
	return elFind(n, func(c *xhtml.Node) bool { return elHas(c, class) })
}

func elText(n *xhtml.Node) string {
	var b strings.Builder
	var rec func(*xhtml.Node, int)
	rec = func(n *xhtml.Node, depth int) {
		if depth > maxElementorHTMLDepth {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == xhtml.TextNode {
				b.WriteString(c.Data)
			}
			rec(c, depth+1)
		}
	}
	rec(n, 0)
	return strings.Join(strings.Fields(b.String()), " ")
}

func elInnerHTML(n *xhtml.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		_ = xhtml.Render(&b, c)
	}
	return strings.TrimSpace(b.String())
}

// elWidgetSettings synthesises the settings the editor would have stored for
// a rendered widget; what it cannot read keeps the inner HTML in "_html".
func elWidgetSettings(el *elElement, w *xhtml.Node) {
	body := elFindClass(w, "elementor-widget-container")
	if body == nil {
		body = w
	}
	set := el.Settings
	html := func() { set["_html"] = elInnerHTML(body) }
	if elFindClass(w, "elementor-form") != nil {
		el.WidgetType = "form"
		html()
		return
	}
	switch el.WidgetType {
	case "heading":
		h := elFind(body, func(c *xhtml.Node) bool {
			switch c.DataAtom {
			case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
				return true
			}
			return false
		})
		if h == nil {
			html()
			return
		}
		set["title"] = elText(h)
		set["header_size"] = h.Data
	case "text-editor":
		set["editor"] = elInnerHTML(body)
	case "image":
		img := elFind(body, func(c *xhtml.Node) bool { return c.DataAtom == atom.Img })
		if img == nil {
			html()
			return
		}
		set["image"] = map[string]any{"url": attr(img, "src"), "alt": attr(img, "alt")}
		// A smaller size than the full file (attachment-medium size-medium)
		// shows at the width the page rendered it.
		for _, c := range strings.Fields(attr(img, "class")) {
			if size, ok := strings.CutPrefix(c, "size-"); ok && size != "full" {
				set["image_size"] = size
				if w, err := strconv.Atoi(attr(img, "width")); err == nil && w > 0 {
					set["_rendered_width"] = float64(w)
				}
			}
		}
	case "button":
		a := elFind(body, func(c *xhtml.Node) bool { return c.DataAtom == atom.A })
		if a == nil {
			html()
			return
		}
		set["text"] = elText(a)
		set["link"] = map[string]any{"url": attr(a, "href")}
	case "icon-list":
		var items []any
		for _, li := range elFindAll(body, func(c *xhtml.Node) bool { return c.DataAtom == atom.Li }) {
			it := map[string]any{"text": elText(li)}
			if t := elFindClass(li, "elementor-icon-list-text"); t != nil {
				it["text"] = elText(t)
			}
			if a := elFind(li, func(c *xhtml.Node) bool { return c.DataAtom == atom.A }); a != nil && attr(a, "href") != "" {
				link := map[string]any{"url": attr(a, "href")}
				if attr(a, "target") == "_blank" {
					link["is_external"] = "on"
				}
				it["link"] = link
			}
			if v := elRenderedIcon(li); v != "" {
				it["selected_icon"] = map[string]any{"value": v}
			}
			items = append(items, it)
		}
		if items == nil {
			html()
			return
		}
		set["icon_list"] = items
	case "video":
		if u := elVideoURL(w, body); u != "" {
			set["youtube_url"] = u
			return
		}
		html()
	case "counter":
		num := elFindClass(body, "elementor-counter-number")
		if num == nil {
			html()
			return
		}
		v := attr(num, "data-to-value")
		if v == "" {
			v = elText(num)
		}
		set["ending_number"] = v
		if t := elFindClass(body, "elementor-counter-title"); t != nil {
			set["title"] = elText(t)
		}
	case "accordion", "toggle", "tabs":
		titles := elFindAll(body, func(c *xhtml.Node) bool {
			return elHas(c, "elementor-tab-title") && !elHas(c, "elementor-tab-mobile-title")
		})
		contents := elFindAll(body, func(c *xhtml.Node) bool { return elHas(c, "elementor-tab-content") })
		if len(titles) == 0 || len(titles) != len(contents) {
			html()
			return
		}
		tabs := make([]any, 0, len(titles))
		for i, t := range titles {
			tabs = append(tabs, map[string]any{"tab_title": elText(t), "tab_content": elInnerHTML(contents[i])})
		}
		set["tabs"] = tabs
	default:
		html()
	}
}

// elRenderedIcon reads the Font Awesome icon of a rendered icon list item: an
// inline <svg class="e-font-icon-svg e-fas-check"> or a font <i class="fas fa-check">.
// An uploaded SVG or picture gives "svg", which matches no icon.
func elRenderedIcon(li *xhtml.Node) string {
	box := elFindClass(li, "elementor-icon-list-icon")
	if box == nil {
		return ""
	}
	if i := elFind(box, func(c *xhtml.Node) bool { return c.DataAtom == atom.I }); i != nil {
		return attr(i, "class")
	}
	if s := elFind(box, func(c *xhtml.Node) bool { return c.Data == "svg" || c.DataAtom == atom.Img }); s != nil {
		for _, c := range strings.Fields(attr(s, "class")) {
			for _, lib := range []string{"e-fas-", "e-far-", "e-fab-"} {
				if name, ok := strings.CutPrefix(c, lib); ok && name != "" {
					return "fa-" + name
				}
			}
		}
		return "svg"
	}
	return ""
}

// elVideoURL reads the video address from the iframe or the widget's data-settings.
func elVideoURL(w, body *xhtml.Node) string {
	if f := elFind(body, func(c *xhtml.Node) bool { return c.DataAtom == atom.Iframe }); f != nil {
		if u := attr(f, "src"); u != "" {
			return u
		}
		if u := attr(f, "data-lazy-load"); u != "" {
			return u
		}
	}
	var cfg struct {
		YouTube string `json:"youtube_url"`
	}
	if raw := attr(w, "data-settings"); raw != "" {
		_ = jsonx.Unmarshal([]byte(raw), &cfg, jsonx.StoredLoose)
	}
	return cfg.YouTube
}
