package wpimport

import (
	"net/url"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
)

// anchorHolders are the elements that keep an id of their own in rich text.
var anchorHolders = map[atom.Atom]bool{
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true,
	atom.Div: true, atom.Span: true, atom.Figure: true, atom.Table: true,
}

// keepAnchors makes the targets of in-page links survive the sanitiser. A
// heading or wrapper keeps its id. On any other element (a list item of the
// footnotes, a button, the old <a name="prices">) an id the body links to moves
// to an empty span at its start.
func keepAnchors(root *xhtml.Node) {
	linked := map[string]bool{}
	var collect func(n *xhtml.Node)
	collect = func(n *xhtml.Node) {
		if n.DataAtom == atom.A {
			if frag, ok := strings.CutPrefix(strings.TrimSpace(attr(n, "href")), "#"); ok && frag != "" {
				linked[frag] = true
				if un, err := url.PathUnescape(frag); err == nil {
					linked[un] = true
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collect(c)
		}
	}
	collect(root)
	seen := map[string]bool{}
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type != xhtml.ElementNode || n == root {
			return
		}
		id := attr(n, "id")
		old := id == "" && n.DataAtom == atom.A
		if old {
			id = attr(n, "name")
		}
		if id == "" {
			return
		}
		ok := entity.AnchorID(id) && !builder.ReservedAnchor(id) && !seen[id]
		if anchorHolders[n.DataAtom] {
			if !ok {
				delAttr(n, "id")
			}
			seen[id] = seen[id] || ok
			return
		}
		// An old named anchor is there to be linked to, from this page or another.
		if !ok || !linked[id] && !old || footnoteAnchor(n, id) {
			return
		}
		seen[id] = true
		delAttr(n, "id", "name")
		span := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Span, Data: "span", Attr: []xhtml.Attribute{{Key: "id", Val: id}}}
		switch n.DataAtom {
		case atom.Img, atom.Hr, atom.Br, atom.Audio, atom.Iframe, atom.Ul, atom.Ol, atom.Tr, atom.Tbody, atom.Thead:
			if p := n.Parent; p.DataAtom != atom.Table && p.DataAtom != atom.Tbody && p.DataAtom != atom.Thead && p.DataAtom != atom.Ul && p.DataAtom != atom.Ol {
				p.InsertBefore(span, n)
			}
		default:
			n.InsertBefore(span, n.FirstChild)
		}
	}
	walk(root)
}

// footnoteAnchor is an id of Hatamoto's own footnotes, which its element keeps.
func footnoteAnchor(n *xhtml.Node, id string) bool {
	return (n.DataAtom == atom.A || n.DataAtom == atom.Li) && (strings.HasPrefix(id, "fn-") || strings.HasPrefix(id, "fnref-"))
}
