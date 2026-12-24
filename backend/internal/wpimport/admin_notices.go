package wpimport

import (
	"slices"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// adminNotices are messages a plugin prints into a page for administrators of
// the old site only, and hides from everybody else by its stylesheet or by
// checking who asks. An import signs in as an administrator, so they arrive in
// the page's content.
var adminNotices = []struct{ Plugin, Attr, Value string }{
	{"Instagram Feed (Smash Balloon)", "id", "sbi_mod_error"},
	{"Custom Facebook Feed (Smash Balloon)", "class", "cff-error-msg"},
}

// cutAdminNotices removes such messages from rendered content and names the
// plugins they came from. Content without one is returned as it was.
func cutAdminNotices(s string) (string, []string) {
	if !slices.ContainsFunc(adminNotices, func(n struct{ Plugin, Attr, Value string }) bool { return strings.Contains(s, n.Value) }) {
		return s, nil
	}
	root := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Body, Data: "body"}
	nodes, err := xhtml.ParseFragment(strings.NewReader(s), root)
	if err != nil {
		return s, nil
	}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	var plugins []string
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		for ch := n.FirstChild; ch != nil; {
			next := ch.NextSibling
			if p := adminNotice(ch); p != "" {
				n.RemoveChild(ch)
				plugins = appendUnique(plugins, p)
			} else {
				walk(ch)
			}
			ch = next
		}
	}
	walk(root)
	if len(plugins) == 0 {
		return s, nil // the name stands in text or in a link
	}
	var b strings.Builder
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		_ = xhtml.Render(&b, c)
	}
	return b.String(), plugins
}

// adminNotice names the plugin whose administrator message n is, "" for
// anything else.
func adminNotice(n *xhtml.Node) string {
	if n.Type != xhtml.ElementNode {
		return ""
	}
	for _, a := range adminNotices {
		if slices.Contains(strings.Fields(attr(n, a.Attr)), a.Value) {
			return a.Plugin
		}
	}
	return ""
}
