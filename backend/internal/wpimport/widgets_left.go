package wpimport

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"strings"

	xhtml "golang.org/x/net/html"
)

// widgetsInFile is the line for an export file: WordPress does not export
// widgets, so the file cannot say which ones the site has.
const widgetsInFile = "Widgets (the blocks in a sidebar or footer of the old site) are not in an export file, so they are not imported. If your old site has them, add their content to your layout parts or sections here."

// fileWarnings says what an export file never holds.
func fileWarnings(d *Dump) []string {
	if !d.RawBodies {
		return nil
	}
	return []string{widgetsInFile}
}

// maxListedWidgets is how many widgets the warning names for each area.
const maxListedWidgets = 8

// widgetArea is a sidebar or footer area of the old site with the names of its
// widgets. The name is empty for widgets read from a public page.
type widgetArea struct {
	Name    string
	Widgets []string
}

// widgetsLeft names the widgets of the old site, which the import does not
// bring. With a login WordPress lists them; without one, the widgets that show
// on the home page and on one post are read from those pages.
func (s *RESTSource) widgetsLeft(ctx context.Context, d *Dump) {
	areas, ok := s.widgetsOfREST(ctx)
	seenOn := ""
	if !ok {
		areas, seenOn = s.widgetsOfPages(ctx, d), " (seen on the public pages; the list can be incomplete)"
	}
	if w := widgetsWarning(areas, seenOn); w != "" {
		d.Warnings = append(d.Warnings, w)
	}
}

func widgetsWarning(areas []widgetArea, seenOn string) string {
	n := 0
	var parts []string
	for _, a := range areas {
		if len(a.Widgets) == 0 {
			continue
		}
		n += len(a.Widgets)
		p := listCapped(a.Widgets, maxListedWidgets)
		if a.Name != "" {
			p = a.Name + ": " + p
		}
		parts = append(parts, p)
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%s of the old site not imported%s. %s. Add the same content to your layout parts or sections.",
		plural(n, "widget", "widgets"), seenOn, strings.Join(parts, "; "))
}

// widgetsOfREST asks WordPress for its widget areas. ok is false when it does
// not tell: without a login, or for a user who may not edit the theme.
func (s *RESTSource) widgetsOfREST(ctx context.Context) (areas []widgetArea, ok bool) {
	if !s.c.Authed() {
		return nil, false
	}
	var sidebars []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	if _, err := s.c.JSON(ctx, "/wp/v2/sidebars", url.Values{"_fields": {"id,name,status"}}, &sidebars); err != nil {
		return nil, false
	}
	var widgets []struct {
		IDBase   string `json:"id_base"`
		Sidebar  string `json:"sidebar"`
		Rendered string `json:"rendered"`
	}
	if _, err := s.c.JSON(ctx, "/wp/v2/widgets", url.Values{"_fields": {"id_base,sidebar,rendered"}}, &widgets); err != nil {
		return nil, false
	}
	for _, sb := range sidebars {
		if sb.Status != "active" || sb.ID == "wp_inactive_widgets" {
			continue // kept from an earlier theme, or parked: the old site does not show them
		}
		a := widgetArea{Name: strings.TrimSpace(html.UnescapeString(sb.Name))}
		for _, w := range widgets {
			if w.Sidebar == sb.ID {
				a.Widgets = append(a.Widgets, widgetOf(w.Rendered, w.IDBase))
			}
		}
		areas = append(areas, a)
	}
	return areas, true
}

// widgetsOfPages reads the widgets of the home page and of one post, where
// themes that keep the sidebar off the home page show it.
func (s *RESTSource) widgetsOfPages(ctx context.Context, d *Dump) []widgetArea {
	home := strings.TrimRight(firstNonEmpty(d.Site.URL, s.c.Base.String()), "/") + "/"
	pages := []string{home}
	for _, it := range d.Items {
		if it.Type == "post" && it.Status == wpPublish && !it.Protected && len(it.Link) > len(home) && strings.HasPrefix(it.Link, home) {
			pages = append(pages, it.Link)
			break
		}
	}
	var a widgetArea
	seen := map[string]bool{}
	for _, p := range pages {
		body, _, err := s.c.Do(ctx, p, designHomeMax)
		if err != nil {
			continue
		}
		for _, w := range pageWidgets(string(body)) {
			if !seen[w.id] {
				seen[w.id] = true
				a.Widgets = append(a.Widgets, w.name)
			}
		}
	}
	return []widgetArea{a}
}

type pageWidget struct{ id, name string }

// pageWidgets finds the widgets in a page: elements with the class "widget"
// and the id WordPress gives each one. Widgets a theme prints itself, such as
// a shop search in the header, have no id and are part of the theme.
func pageWidgets(page string) []pageWidget {
	doc, err := xhtml.Parse(strings.NewReader(page))
	if err != nil {
		return nil
	}
	var out []pageWidget
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && hasClassToken(n, "widget") && attr(n, "id") != "" && widgetClass(n) != "" {
			out = append(out, pageWidget{attr(n, "id"), leftWidgetName(n, "")})
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return out
}

// widgetOf names a widget of the REST API by its rendered markup, or by its
// kind when it renders nothing.
func widgetOf(rendered, idBase string) string {
	doc, err := xhtml.Parse(strings.NewReader(rendered))
	if err != nil {
		return widgetKind(idBase)
	}
	return leftWidgetName(doc, idBase)
}

// leftWidgetName is the kind of a widget with its title or first words, so that
// the owner can tell which one it is.
func leftWidgetName(n *xhtml.Node, idBase string) string {
	kind, title := "", ""
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode {
			if kind == "" {
				kind = widgetClass(n)
			}
			if title == "" {
				switch n.Data {
				case "script", "style":
					return
				case "h1", "h2", "h3", "h4", "h5", "h6":
					title = widgetWords(n)
				default:
					if hasClassToken(n, "widget-title") || hasClassToken(n, "widgettitle") {
						title = widgetWords(n)
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	if idBase != "" && (kind == "" || idBase != "block") {
		kind = idBase
	}
	name := widgetKind(kind)
	if title == "" && (name == "text" || name == "block" || name == "custom html") {
		title = widgetWords(n)
	}
	if title != "" && !strings.EqualFold(title, name) {
		name += fmt.Sprintf(" %q", title)
	}
	return name
}

// widgetClass is the kind in the classes of a widget: "search" for
// "widget widget_block widget_search", "block" when only that is known.
func widgetClass(n *xhtml.Node) string {
	kind := ""
	for _, c := range strings.Fields(attr(n, "class")) {
		if k, ok := strings.CutPrefix(c, "widget_"); ok && k != "" && (kind == "" || kind == "block") {
			kind = k
		}
	}
	return kind
}

func widgetKind(k string) string {
	k = strings.ToLower(strings.TrimSpace(strings.NewReplacer("_", " ", "-", " ").Replace(k)))
	if k == "" {
		return "widget"
	}
	return k
}

// widgetWords is the text of a node, cut at a word after 40 characters.
func widgetWords(n *xhtml.Node) string {
	var words []string
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.TextNode {
			words = append(words, strings.Fields(n.Data)...)
		}
		if n.Type == xhtml.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	out := ""
	for _, w := range words {
		if len([]rune(out))+len([]rune(w)) > 40 {
			if out == "" {
				return string([]rune(w)[:40]) + "..."
			}
			return out + "..."
		}
		out = strings.TrimSpace(out + " " + w)
	}
	return out
}
