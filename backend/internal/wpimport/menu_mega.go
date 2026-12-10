package wpimport

import (
	"sort"
	"strconv"
	"strings"
)

// Mega-menu plugins whose item meta the import reads.
const (
	megaMMM   = "Max Mega Menu"
	megaUber  = "UberMenu"
	megaQuad  = "QuadMenu"
	metaMMM   = "_megamenu"
	metaUberA = "_ubermenu_settings"
	metaUberB = "_uber_menu_item_settings"
	metaUberT = "_ubermenu_custom_item_type"
	metaQuad  = "_menu_item_quadmenu"
)

// megaMenuItem reads the mega-menu plugin meta of one menu item; every value is
// untrusted. layout is set for an item that is layout only (it is left out and
// its links move up), mega names the plugin whose mega-menu parent or layout
// item this is, unread names a plugin whose settings are in a shape this does
// not know (the item stays a plain link). Detection is by the plugins' own
// item meta only: never by title, URL or CSS class.
func megaMenuItem(meta map[string]string) (layout, mega, unread string) {
	note := func(plugin string, claim, known bool) {
		if !known && unread == "" {
			unread = plugin
		}
		if claim && mega == "" {
			mega = plugin
		}
	}
	if layout = quadMenuLayout(meta[metaQuad]); layout != "" {
		mega = megaQuad
	}
	claim, known := maxMegaMenu(meta[metaMMM])
	note(megaMMM, claim, known)
	settings := meta[metaUberA]
	if settings == "" {
		settings = meta[metaUberB]
	}
	uberLay, claim, known := uberMenu(settings, meta[metaUberT])
	if layout == "" {
		layout = uberLay
	}
	note(megaUber, claim, known)
	return layout, mega, unread
}

// phpArrayValue parses an untrusted serialised PHP array. ok is false for
// anything else, including a malformed array.
func phpArrayValue(s string) (arr *phpArray, ok bool) {
	if !strings.HasPrefix(s, "a:") {
		return nil, false
	}
	v, err := phpUnserialize(s)
	if err != nil {
		return nil, false
	}
	arr, ok = v.(*phpArray)
	return arr, ok
}

// mmmType maps the Max Mega Menu "type" values to whether the item opens a
// mega panel (true) or an ordinary flyout (false).
var mmmType = map[string]bool{"megamenu": true, "grid": true, "tabbed": true, "flyout": false}

// mmmKeys are the other keys Max Mega Menu stores in an item's _megamenu.
var mmmKeys = map[string]bool{
	"icon": true, "hide_text": true, "hide_arrow": true, "disable_link": true,
	"hide_on_mobile": true, "hide_on_desktop": true, "item_align": true, "align": true,
	"panel_columns": true, "mega_menu_columns": true, "submenu_columns": true,
	"hide_sublevels": true, "collapse_children": true, "close_after_click": true,
	"styles": true, "grid": true, "icon_position": true,
	"mega_menu_order": true, "hide_sub_menu_on_mobile": true,
}

// maxMegaMenu reads the _megamenu item meta of Max Mega Menu. mega is true for
// a mega parent; known is false when the value is not in a shape this knows.
func maxMegaMenu(v string) (mega, known bool) {
	if v == "" {
		return false, true
	}
	arr, ok := phpArrayValue(v)
	if !ok {
		if strings.HasPrefix(v, "a:") { // malformed array: match the serialised pair itself
			for _, t := range []string{"megamenu", "grid", "tabbed"} {
				if strings.Contains(v, `s:4:"type";s:`+strconv.Itoa(len(t))+`:"`+t+`"`) {
					return true, true
				}
			}
		}
		return false, false
	}
	if _, has := arr.Vals["type"]; has {
		t, scalar := phpScalar(arr.Vals["type"])
		claim, listed := mmmType[t]
		if !scalar || !listed {
			return false, false
		}
		return claim, true
	}
	for _, k := range arr.Keys {
		if !mmmKeys[k] {
			return false, false
		}
	}
	return false, true
}

// uberLayout are the _ubermenu_custom_item_type values of items that are
// structure, not links.
var uberLayout = map[string]bool{
	"row": true, "column": true, "tabs": true, "divider": true, "custom_content": true,
	"widget_area": true, "menu_segment": true, "dynamic_posts": true, "dynamic_terms": true,
}

// uberMenu reads the UberMenu item meta: the item's settings array and its
// custom item type. layout is the custom type of a layout-only item, mega is
// true for a mega or tabs parent, known is false for an unrecognised shape.
func uberMenu(settings, customType string) (layout string, mega, known bool) {
	known = true
	if customType != "" {
		if uberLayout[customType] {
			layout, mega = customType, true
		} else {
			known = false
		}
	}
	if settings == "" {
		return layout, mega, known
	}
	arr, ok := phpArrayValue(settings)
	if !ok {
		if strings.HasPrefix(settings, "a:") { // malformed array: match the serialised pair itself
			if strings.Contains(settings, `s:12:"submenu_type";s:4:"mega"`) || strings.Contains(settings, `s:12:"submenu_type";s:4:"tabs"`) {
				return layout, true, known
			}
		}
		return layout, mega, false
	}
	if _, has := arr.Vals["submenu_type"]; !has {
		return layout, mega, known
	}
	t, scalar := phpScalar(arr.Vals["submenu_type"])
	switch {
	case !scalar:
		known = false
	case t == "mega" || t == "tabs":
		mega = true
	case t == "" || t == "auto" || t == "flyout" || t == "stack":
	default:
		known = false
	}
	return layout, mega, known
}

// menuMega lists the plugins whose mega-menu layout a menu used (sorted,
// unique) and, per plugin, how many items had settings the import did not
// recognise (nil when none).
func menuMega(items []MenuItem) (plugins []string, unread map[string]int) {
	seen := map[string]bool{}
	for _, it := range items {
		if it.Mega != "" && !seen[it.Mega] {
			seen[it.Mega] = true
			plugins = append(plugins, it.Mega)
		}
		if it.MegaUnread != "" {
			if unread == nil {
				unread = map[string]int{}
			}
			unread[it.MegaUnread]++
		}
	}
	sort.Strings(plugins)
	return plugins, unread
}
