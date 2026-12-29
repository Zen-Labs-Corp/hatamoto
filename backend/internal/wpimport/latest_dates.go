package wpimport

import (
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// latestDates puts the dates of the latest posts and latest comments blocks on
// a line of their own. WordPress writes the date in a <time> right behind the
// title and leaves the line break to its stylesheet; page text keeps no <time>,
// so the date stuck to the title.
func latestDates(n *xhtml.Node) {
	if n.Type == xhtml.ElementNode && n.DataAtom == atom.Time && strings.HasPrefix(strings.TrimSpace(attr(n, "class")), "wp-block-latest-") {
		n.DataAtom, n.Data = atom.Div, "div"
		n.Attr = []xhtml.Attribute{{Key: "class", Val: attr(n, "class")}}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		latestDates(c)
	}
}
