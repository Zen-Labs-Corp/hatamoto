package wpimport

import (
	"reflect"
	"testing"
)

// restRoutes adds the empty collections a REST load reads before the menus.
func restRoutes(routes map[string]string) map[string]string {
	for _, r := range []string{"/wp/v2/posts", "/wp/v2/pages", "/wp/v2/media", "/wp/v2/users", "/wp/v2/categories", "/wp/v2/tags"} {
		routes[r] = `[]`
	}
	routes["/wp/v2/types"] = `{}`
	return routes
}

// The REST answers below are hand-built from the WordPress REST API and the
// Max Mega Menu documented item meta format, not taken from a real site.

func TestRESTMenusLocationsAndMegaMeta(t *testing.T) {
	fs := newFormsSite(t, `"wp/v2"`, restRoutes(map[string]string{
		"/wp/v2/menus": `[{"id":5,"name":"Main","slug":"main","locations":["footer-menu","top-menu"]}]`,
		"/wp/v2/menu-items": `[
 {"id":1,"title":{"rendered":"Products"},"url":"https://old.example/products/","parent":0,"menu_order":1,"type":"custom","object":"custom","object_id":1,"target":"",
  "meta":{"_megamenu":"a:1:{s:4:\"type\";s:8:\"megamenu\";}"}},
 {"id":2,"title":{"rendered":"About"},"url":"https://old.example/about/","parent":1,"menu_order":2,"type":"custom","object":"custom","object_id":2,"target":"",
  "classes":["mega-menu"],"meta":[]},
 {"id":3,"title":{"rendered":"Odd"},"url":"https://old.example/odd/","parent":0,"menu_order":3,"type":"custom","object":"custom","object_id":3,"target":"",
  "meta":{"_megamenu":"a:1:{s:4:\"type\";s:8:\"carousel\";}","_ubermenu_settings":["not","a","string"]}}
]`,
	}))
	d := fs.load(t, true)
	if len(d.Menus) != 1 {
		t.Fatalf("menus = %+v", d.Menus)
	}
	m := d.Menus[0]
	if want := []string{"footer-menu", "top-menu"}; !reflect.DeepEqual(m.Locations, want) {
		t.Errorf("Locations = %v, want %v", m.Locations, want)
	}
	if len(m.Items) != 3 {
		t.Fatalf("items = %+v", m.Items)
	}
	if it := m.Items[0]; it.Mega != megaMMM || it.MegaUnread != "" || it.Layout != "" {
		t.Errorf("item 1 = %+v, want a Max Mega Menu claim", it)
	}
	if it := m.Items[1]; it.Mega != "" || it.MegaUnread != "" || it.Layout != "" {
		t.Errorf("item 2 = %+v, want no claim (CSS classes are ignored)", it)
	}
	if it := m.Items[2]; it.Mega != "" || it.MegaUnread != megaMMM {
		t.Errorf("item 3 = %+v, want an unread Max Mega Menu shape", it)
	}
}

func TestRESTMenusWithoutMetaMakeNoClaim(t *testing.T) {
	fs := newFormsSite(t, `"wp/v2"`, restRoutes(map[string]string{
		"/wp/v2/menus": `[{"id":5,"name":"Main","slug":"main","locations":["primary"]}]`,
		"/wp/v2/menu-items": `[
 {"id":1,"title":{"rendered":"Home"},"url":"https://old.example/","parent":0,"menu_order":1,"type":"custom","object":"custom","object_id":1,"target":"","classes":["mega-menu","menu-item"]},
 {"id":2,"title":{"rendered":"Shop"},"url":"https://old.example/shop/","parent":0,"menu_order":2,"type":"custom","object":"custom","object_id":2,"target":"","meta":{}}
]`,
	}))
	d := fs.load(t, true)
	if len(d.Menus) != 1 || len(d.Menus[0].Items) != 2 {
		t.Fatalf("menus = %+v", d.Menus)
	}
	for _, it := range d.Menus[0].Items {
		if it.Mega != "" || it.MegaUnread != "" || it.Layout != "" {
			t.Errorf("%q = %+v, want no claim", it.Title, it)
		}
	}
	if plugins, unread := menuMega(d.Menus[0].Items); plugins != nil || unread != nil {
		t.Errorf("menuMega = %v %v", plugins, unread)
	}
}
