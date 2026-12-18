package wpimport

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
)

// A block theme (Twenty Twenty-Five and the other default themes since 2023)
// does not show the classic menus of Appearance > Menus. Its header holds a
// Navigation block, and the links of that block live in a wp_navigation post
// (Appearance > Editor > Navigation). The readers turn those posts into menus
// (Menu.Block) and placeNavigationMenus decides which menu the old site shows.

// navPost is a published wp_navigation post as a reader found it.
type navPost struct {
	ID, Slug, Title, Body string
	Date, Modified        time.Time
}

// headerNav is the Navigation block of a block theme's header template part.
type headerNav struct {
	Found  bool   // the header has a Navigation block
	Ref    string // the wp_navigation post it shows; "" for WordPress's fallback
	Inline string // the links typed into the block itself, when it has no ref
}

// themeKind is what a reader knows about the old site's active theme.
type themeKind int

const (
	themeUnknown themeKind = iota // a WXR export, or REST without the themes route
	themeClassic
	themeBlock
)

var (
	// blockTokenRe is a block delimiter as WordPress's parser reads it: an
	// optional closer, the name, optional JSON attributes and an optional
	// self-closing slash. Attribute JSON never holds "-->" (WordPress escapes
	// "--", "<" and ">" in it).
	blockTokenRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?s)<!--\s+(/)?wp:([a-z][a-z0-9_-]*(?:/[a-z][a-z0-9_-]*)?)\s+(?:(\{.*?\})\s+)?(/)?-->`)
	})
)

// navLink is the attributes of a navigation-link or navigation-submenu block.
type navLink struct {
	Label         string `json:"label"`
	URL           string `json:"url"`
	ID            wpID   `json:"id"`
	Type          string `json:"type"`
	Kind          string `json:"kind"`
	OpensInNewTab bool   `json:"opensInNewTab"`
	ParentPageID  wpID   `json:"parentPageID"`
}

// navBlockNames are the names the report uses for blocks of a navigation that
// are not links and are left out.
var navBlockNames = map[string]string{
	"search": "search box", "social-links": "social icons", "social-link": "social icons", "site-logo": "site logo",
	"site-title": "site title", "loginout": "log in link", "buttons": "buttons", "button": "buttons", "spacer": "spacer",
}

// navigationItems converts the blocks of a navigation into menu items. Links
// and submenus keep their nesting; a page list becomes the published pages,
// nested under their parents, in WordPress's order; a home link points at the
// site's home. Other blocks (search, social icons) are left out and named in
// leftOut. prefix makes the item ids unique within the menu.
func navigationItems(body, prefix, home string, pages []Item) (items []MenuItem, leftOut []string) {
	var stack []string // ids of the open submenus
	n := 0
	add := func(it MenuItem) string {
		n++
		it.ID = prefix + strconv.Itoa(n)
		it.Order = n
		if len(stack) > 0 {
			it.ParentID = stack[len(stack)-1]
		}
		items = append(items, it)
		return it.ID
	}
	skipDepth := 0 // inside a block whose children are not links (a page list's items)
	for _, m := range blockTokenRe().FindAllStringSubmatch(body, -1) {
		closer, name, attrs, void := m[1] != "", strings.TrimPrefix(m[2], "core/"), m[3], m[4] != ""
		if skipDepth > 0 {
			switch {
			case closer && name == "page-list":
				skipDepth--
			case !closer && !void && name == "page-list":
				skipDepth++
			}
			continue
		}
		var a navLink
		if attrs != "" {
			_ = jsonx.Unmarshal([]byte(attrs), &a, remoteOpts)
		}
		switch name {
		case "navigation-link", "navigation-submenu":
			if closer {
				if name == "navigation-submenu" && len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
				continue
			}
			id := add(navLinkItem(a))
			if name == "navigation-submenu" && !void {
				stack = append(stack, id)
			}
		case "home-link":
			if !closer {
				add(MenuItem{Title: firstNonEmpty(stripTags(a.Label), "Home"), URL: home + "/", Type: "custom"})
			}
		case "page-list":
			if closer {
				continue
			}
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			for _, it := range pageListItems(pages, strconv.Itoa(int(a.ParentPageID)), prefix+"p", parent) {
				n++
				it.Order = n
				items = append(items, it)
			}
			if !void {
				skipDepth = 1
			}
		case "page-list-item", "navigation":
		default:
			if !closer {
				leftOut = appendUnique(leftOut, firstNonEmpty(navBlockNames[strings.TrimPrefix(name, "core/")], name))
			}
		}
	}
	return items, leftOut
}

// navLinkItem is the menu item of a navigation link: a link to a post or page
// keeps its id, so it points at the imported entry; any other link keeps its
// URL (a category link is mapped to the new archive by its address).
func navLinkItem(a navLink) MenuItem {
	it := MenuItem{Title: stripTags(a.Label), URL: a.URL, Type: "custom", NewTab: a.OpensInNewTab}
	if a.Kind == "post-type" && a.ID > 0 {
		it.Type, it.Object, it.ObjectID = "post_type", firstNonEmpty(a.Type, "page"), strconv.Itoa(int(a.ID))
	}
	return it
}

// pageListItems are the published pages under parent ("0" for all), as the
// Page List block shows them: by menu order, then title, each followed by its
// children. Password-protected pages import as drafts, so they are left out.
func pageListItems(pages []Item, root, prefix, parentID string) []MenuItem {
	children := map[string][]Item{}
	known := map[string]bool{}
	for _, p := range pages {
		if p.Type == "page" && p.Status == wpPublish && !p.Protected {
			known[p.ID] = true
		}
	}
	for _, p := range pages {
		if !known[p.ID] {
			continue
		}
		parent := p.ParentID
		if !known[parent] {
			parent = "0"
		}
		children[parent] = append(children[parent], p)
	}
	for _, list := range children {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].MenuOrder != list[j].MenuOrder {
				return list[i].MenuOrder < list[j].MenuOrder
			}
			return strings.ToLower(list[i].Title) < strings.ToLower(list[j].Title)
		})
	}
	var out []MenuItem
	var walk func(parent, parentID string, depth int)
	walk = func(parent, parentID string, depth int) {
		if depth > maxMenuDepth {
			return
		}
		for _, p := range children[parent] {
			id := prefix + p.ID
			out = append(out, MenuItem{ID: id, ParentID: parentID, Title: p.Title, URL: p.Link, Type: "post_type", Object: "page", ObjectID: p.ID})
			walk(p.ID, id, depth+1)
		}
	}
	if root == "" {
		root = "0"
	}
	walk(root, parentID, 0)
	return out
}

// onlyPageList reports whether a navigation is WordPress's own first menu: a
// lone Page List block, which WordPress creates the first time a block theme
// shows its header. Nobody chose it, so it never beats a classic menu that
// somebody did.
func onlyPageList(body string) bool {
	names := 0
	for _, m := range blockTokenRe().FindAllStringSubmatch(body, -1) {
		if m[1] != "" {
			continue
		}
		names++
		if name := strings.TrimPrefix(m[2], "core/"); name != "page-list" && name != "page-list-item" {
			return false
		}
	}
	return names > 0
}

// headerNavigation finds the Navigation block of a header template part.
func headerNavigation(body string) headerNav {
	toks := blockTokenRe().FindAllStringSubmatchIndex(body, -1)
	for i, t := range toks {
		closer, name := t[2] >= 0, body[t[4]:t[5]]
		if closer || strings.TrimPrefix(name, "core/") != "navigation" {
			continue
		}
		h := headerNav{Found: true}
		if t[6] >= 0 {
			var a struct {
				Ref wpID `json:"ref"`
			}
			if _ = jsonx.Unmarshal([]byte(body[t[6]:t[7]]), &a, remoteOpts); a.Ref > 0 {
				h.Ref = strconv.Itoa(int(a.Ref))
				return h
			}
		}
		if t[8] >= 0 { // self-closing: WordPress shows its fallback
			return h
		}
		depth := 1
		for _, u := range toks[i+1:] {
			if strings.TrimPrefix(body[u[4]:u[5]], "core/") != "navigation" || u[8] >= 0 {
				continue
			}
			if u[2] >= 0 {
				depth--
			} else {
				depth++
			}
			if depth == 0 {
				h.Inline = body[t[1]:u[0]]
				break
			}
		}
		return h
	}
	return headerNav{}
}

// navMenuID is the id-map key of a navigation menu: wp_navigation post ids and
// classic menu term ids are separate number ranges.
func navMenuID(postID string) string { return "navigation-" + postID }

// placeNavigationMenus adds the navigation menus of a block theme to d.Menus
// and decides which menu the old site shows in its header:
//   - block theme: the navigation of its header part (the post it refers to,
//     the links typed into it, or WordPress's fallback, the newest published
//     navigation) takes the header, and the classic menus, which a block theme
//     does not show, get no location;
//   - classic theme: navigation posts are not shown, so they are not imported;
//   - unknown (an export file): without classic menus the navigation is the
//     menu; with both, the one changed last is taken to be the one in use, and
//     a warning says so. WordPress's own page list never beats a classic menu.
func placeNavigationMenus(d *Dump, theme themeKind, themeName string, posts []navPost, hdr headerNav) {
	home := strings.TrimRight(d.Site.URL, "/")
	var pages []Item
	for _, it := range d.Items {
		if it.Type == "page" {
			pages = append(pages, it)
		}
	}
	var block []Menu
	shown, fallback := -1, -1 // the post the header refers to; the newest published one
	var newest time.Time
	for _, p := range posts {
		items, leftOut := navigationItems(p.Body, "nav"+p.ID+"-", home, pages)
		if len(items) == 0 {
			continue
		}
		m := Menu{ID: navMenuID(p.ID), Slug: firstNonEmpty(p.Slug, "navigation"), Name: firstNonEmpty(strings.TrimSpace(p.Title), "Navigation"),
			Items: items, Block: true, LeftOut: leftOut, Modified: firstTime(p.Modified, p.Date), onlyPages: onlyPageList(p.Body)}
		if hdr.Ref != "" && hdr.Ref == p.ID {
			shown = len(block)
		}
		if fallback < 0 || p.Date.After(newest) {
			fallback, newest = len(block), p.Date
		}
		block = append(block, m)
	}
	if shown < 0 {
		shown = fallback
	}
	if hdr.Inline != "" {
		if items, leftOut := navigationItems(hdr.Inline, "navh-", home, pages); len(items) > 0 {
			block = append(block, Menu{ID: navMenuID("header"), Slug: "header-navigation", Name: "Header navigation", Items: items, Block: true, LeftOut: leftOut})
			shown = len(block) - 1
		}
	}
	if len(block) == 0 {
		return
	}
	classic := len(d.Menus)
	switch theme {
	case themeClassic:
		var named []string
		for _, m := range block {
			if !m.onlyPages {
				named = append(named, strconv.Quote(m.Name))
			}
		}
		if len(named) > 0 {
			d.Warnings = append(d.Warnings, fmt.Sprintf("block theme menu %s not imported: the active theme%s does not show it", strings.Join(named, ", "), themeLabel(themeName)))
		}
		return
	case themeBlock:
		if shown < 0 {
			break
		}
		for i := range d.Menus {
			if len(d.Menus[i].Locations) == 0 {
				d.Menus[i].NotShown = "not shown by the block theme"
			}
		}
	default:
		if shown < 0 || classic == 0 {
			break
		}
		last, name := lastChangedClassic(d.Menus)
		switch {
		case block[shown].onlyPages:
			block = append(block[:shown], block[shown+1:]...)
			shown = -1
		case !block[shown].Modified.After(last):
			d.Warnings = append(d.Warnings, fmt.Sprintf("the export file does not say which theme the site uses: the classic menu %q was changed after the block theme menu %q, so it is taken as the menu in use and %q is imported without a location; if the old site showed %q, choose it under Theme > Menus",
				name, block[shown].Name, block[shown].Name, block[shown].Name))
			shown = -1
		default:
			for i := range d.Menus {
				d.Menus[i].NotShown = "probably not shown by the theme (see the warnings)"
			}
			d.Warnings = append(d.Warnings, fmt.Sprintf("the export file does not say which theme the site uses: the block theme menu %q was changed after the classic menu %q, so it goes in the main navigation and the classic menus get no location; if the old site showed %q, choose it under Theme > Menus",
				block[shown].Name, name, name))
		}
	}
	if shown >= 0 {
		block[shown].Shown = menu.LocationHeader
	}
	d.Menus = append(d.Menus, block...)
}

// lastChangedClassic is the newest change among the classic menus, and the
// name of the menu it was in.
func lastChangedClassic(menus []Menu) (time.Time, string) {
	var last time.Time
	name := ""
	for _, m := range menus {
		if m.Block {
			continue
		}
		if name == "" || m.Modified.After(last) {
			last, name = m.Modified, m.Name
		}
	}
	return last, name
}

func firstTime(v ...time.Time) time.Time {
	for _, t := range v {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

func themeLabel(name string) string {
	if name == "" {
		return ""
	}
	return " (" + name + ")"
}
