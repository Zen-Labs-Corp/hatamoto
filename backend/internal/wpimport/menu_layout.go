package wpimport

import "strings"

// quadMenuLayout returns "column" or "widget" when the _menu_item_quadmenu
// meta marks a QuadMenu layout item, "" otherwise. The value is untrusted.
func quadMenuLayout(meta string) string {
	if meta == "" {
		return ""
	}
	kind := ""
	parsed := false
	if strings.HasPrefix(meta, "a:") {
		if v, err := phpUnserialize(meta); err == nil {
			kind, parsed = phpText(v, "quadmenu"), true
		}
	}
	if !parsed { // malformed array: match the serialised pair itself
		for _, k := range []string{"column", "widget"} {
			if strings.Contains(meta, `"quadmenu";s:6:"`+k+`"`) {
				kind = k
			}
		}
	}
	if kind == "column" || kind == "widget" {
		return kind
	}
	return ""
}

// maxMenuDepth is the deepest parent chain menuItems follows.
const maxMenuDepth = 8

// flattenLayout leaves out mega-menu layout items and moves every other item
// up to its nearest ancestor that is not one (top level when there is none).
// Order is kept. removed holds the titles of the items left out. A chain
// longer than maxMenuDepth, or a cycle, keeps the item's ParentID: menuItems
// then reports it as a broken parent.
func flattenLayout(items []MenuItem) (kept []MenuItem, removed []string) {
	byID := make(map[string]MenuItem, len(items))
	for _, it := range items {
		byID[it.ID] = it
	}
	for _, it := range items {
		if it.Layout != "" {
			removed = append(removed, firstNonEmpty(it.Title, it.Layout))
			continue
		}
		p, ok := it.ParentID, true
		for depth := 0; p != ""; depth++ {
			par, found := byID[p]
			if !found || par.Layout == "" {
				break
			}
			if depth >= maxMenuDepth {
				ok = false
				break
			}
			p = par.ParentID
		}
		if ok {
			it.ParentID = p
		}
		kept = append(kept, it)
	}
	return kept, removed
}
