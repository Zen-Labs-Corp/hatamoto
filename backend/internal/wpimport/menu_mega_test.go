package wpimport

import (
	"reflect"
	"strconv"
	"testing"
)

// The meta values below are hand-built from the plugins' documented data
// formats (Max Mega Menu, UberMenu, QuadMenu item postmeta), not taken from a
// real export.

func phpStr(s string) string { return "s:" + strconv.Itoa(len(s)) + `:"` + s + `";` }

func TestMegaMenuItem(t *testing.T) {
	mmm := func(v string) map[string]string { return map[string]string{"_megamenu": v} }
	uber := func(v string) map[string]string { return map[string]string{"_ubermenu_settings": v} }
	type res struct{ layout, mega, unread string }
	for _, c := range []struct {
		name string
		meta map[string]string
		want res
	}{
		{"no meta", nil, res{}},
		{"mmm megamenu", mmm(`a:1:{s:4:"type";s:8:"megamenu";}`), res{mega: megaMMM}},
		{"mmm grid", mmm(`a:1:{s:4:"type";s:4:"grid";}`), res{mega: megaMMM}},
		{"mmm tabbed", mmm(`a:1:{s:4:"type";s:6:"tabbed";}`), res{mega: megaMMM}},
		{"mmm flyout is no claim", mmm(`a:1:{s:4:"type";s:6:"flyout";}`), res{}},
		{"mmm known keys without type", mmm(`a:2:{s:4:"icon";s:4:"dash";s:9:"hide_text";s:2:"on";}`), res{}},
		{"mmm child of a mega panel", mmm(`a:2:{` + phpStr("mega_menu_columns") + phpStr("2") + phpStr("mega_menu_order") + `i:3;` + `}`), res{}},
		{"mmm hide sub menu on mobile", mmm(`a:1:{` + phpStr("hide_sub_menu_on_mobile") + phpStr("true") + `}`), res{}},
		{"mmm empty array", mmm(`a:0:{}`), res{}},
		{"mmm empty value", mmm(``), res{}},
		{"mmm unknown type", mmm(`a:1:{s:4:"type";s:8:"carousel";}`), res{unread: megaMMM}},
		{"mmm type is an array", mmm(`a:1:{s:4:"type";a:0:{}}`), res{unread: megaMMM}},
		{"mmm unknown key without type", mmm(`a:1:{s:5:"hello";s:1:"x";}`), res{unread: megaMMM}},
		{"mmm not an array", mmm(`s:8:"megamenu";`), res{unread: megaMMM}},
		{"mmm garbage", mmm(`megamenu`), res{unread: megaMMM}},
		{"mmm malformed array with the exact pair is not a claim", mmm(`a:9:{s:4:"type";s:8:"megamenu";`), res{unread: megaMMM}},
		{"mmm malformed array without a known pair", mmm(`a:9:{s:4:"type";s:8:"carousel";`), res{unread: megaMMM}},
		{"mmm pair inside another value", mmm(`a:1:{` + phpStr("note") + phpStr(`s:4:"type";s:8:"megamenu"`) + `}`), res{unread: megaMMM}},
		{"uber mega", uber(`a:1:{s:12:"submenu_type";s:4:"mega";}`), res{mega: megaUber}},
		{"uber tabs", uber(`a:1:{s:12:"submenu_type";s:4:"tabs";}`), res{mega: megaUber}},
		{"uber flyout", uber(`a:1:{s:12:"submenu_type";s:6:"flyout";}`), res{}},
		{"uber auto", uber(`a:1:{s:12:"submenu_type";s:4:"auto";}`), res{}},
		{"uber stack", uber(`a:1:{s:12:"submenu_type";s:5:"stack";}`), res{}},
		{"uber without submenu_type", uber(`a:1:{s:4:"icon";s:4:"home";}`), res{}},
		{"uber unknown submenu_type", uber(`a:1:{s:12:"submenu_type";s:5:"weird";}`), res{unread: megaUber}},
		{"uber not an array", uber(`mega`), res{unread: megaUber}},
		{"uber malformed array with the exact pair is not a claim", uber(`a:4:{s:12:"submenu_type";s:4:"mega";`), res{unread: megaUber}},
		{"uber pair inside another value", uber(`a:1:{` + phpStr("note") + phpStr(`s:12:"submenu_type";s:4:"mega"`) + `}`), res{}},
		{"uber settings under the other key", map[string]string{"_uber_menu_item_settings": `a:1:{s:12:"submenu_type";s:4:"mega";}`}, res{mega: megaUber}},
		{"uber column", map[string]string{"_ubermenu_custom_item_type": "column"}, res{layout: "column", mega: megaUber}},
		{"uber row", map[string]string{"_ubermenu_custom_item_type": "row"}, res{layout: "row", mega: megaUber}},
		{"uber unknown custom type", map[string]string{"_ubermenu_custom_item_type": "hologram"}, res{unread: megaUber}},
		{"quadmenu column", map[string]string{"_menu_item_quadmenu": `a:1:{s:8:"quadmenu";s:6:"column";}`}, res{layout: "column", mega: megaQuad}},
		{"quadmenu plain item", map[string]string{"_menu_item_quadmenu": `a:1:{s:8:"quadmenu";s:4:"item";}`}, res{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			layout, mega, unread := megaMenuItem(c.meta)
			if got := (res{layout, mega, unread}); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestMenuMega(t *testing.T) {
	plugins, unread := menuMega([]MenuItem{
		{Mega: megaUber}, {Mega: megaMMM}, {Mega: megaUber}, {MegaUnread: megaMMM}, {MegaUnread: megaMMM}, {},
	})
	if want := []string{megaMMM, megaUber}; !reflect.DeepEqual(plugins, want) {
		t.Errorf("plugins = %v, want %v", plugins, want)
	}
	if want := map[string]int{megaMMM: 2}; !reflect.DeepEqual(unread, want) {
		t.Errorf("unread = %v, want %v", unread, want)
	}
	if p, u := menuMega([]MenuItem{{}}); p != nil || u != nil {
		t.Errorf("no plugin: got %v %v", p, u)
	}
}
