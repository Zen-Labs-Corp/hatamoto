package wpimport

import (
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/menu"
)

// headerNavBody is the wp_navigation post a WordPress 7.2 test site saved for
// its Twenty Twenty-Five header (Appearance > Editor > Navigation), with the
// site address replaced.
const headerNavBody = `<!-- wp:navigation-link {"label":"Menu","type":"page","id":23,"url":"https://old.example/menu/","kind":"post-type"} /-->
<!-- wp:navigation-submenu {"label":"Order","type":"page","id":42,"url":"https://old.example/custom-cakes/","kind":"post-type"} -->
<!-- wp:navigation-link {"label":"Custom cakes","type":"page","id":42,"url":"https://old.example/custom-cakes/","kind":"post-type"} /-->
<!-- wp:navigation-link {"label":"Gift boxes","type":"page","id":43,"url":"https://old.example/gift-boxes/","kind":"post-type"} /-->
<!-- wp:navigation-link {"label":"Catering","type":"page","id":30,"url":"https://old.example/catering/","kind":"post-type"} /-->
<!-- /wp:navigation-submenu -->
<!-- wp:navigation-link {"label":"Visit us","type":"page","id":40,"url":"https://old.example/visit-us/","kind":"post-type"} /-->
<!-- wp:navigation-link {"label":"Contact","type":"page","id":24,"url":"https://old.example/contact/","kind":"post-type"} /-->
<!-- wp:navigation-link {"label":"Order online","url":"https://example.com/order","kind":"custom"} /-->`

// menuShape is a menu item as "title -> target", indented by depth.
func menuShape(items []MenuItem) []string {
	depth := map[string]int{}
	var out []string
	for _, it := range items {
		d := 0
		if it.ParentID != "" {
			d = depth[it.ParentID] + 1
		}
		depth[it.ID] = d
		target := it.URL
		if it.Type == "post_type" {
			target = it.Object + ":" + it.ObjectID
		}
		if it.NewTab {
			target += " (new tab)"
		}
		out = append(out, strings.Repeat("  ", d)+it.Title+" -> "+target)
	}
	return out
}

func TestNavigationItems(t *testing.T) {
	pages := []Item{
		{ID: "10", Type: "page", Status: wpPublish, Title: "Zebra", Link: "https://old.example/zebra/"},
		{ID: "11", Type: "page", Status: wpPublish, Title: "About", Link: "https://old.example/about/", MenuOrder: 2},
		{ID: "12", Type: "page", Status: wpPublish, Title: "Team", ParentID: "11", Link: "https://old.example/about/team/"},
		{ID: "13", Type: "page", Status: wpDraft, Title: "Draft"},
		{ID: "14", Type: "page", Status: wpPublish, Title: "Secret", Protected: true},
		{ID: "15", Type: "post", Status: wpPublish, Title: "A post"},
		{ID: "16", Type: "page", Status: wpPublish, Title: "Home", Link: "https://old.example/"},
	}
	cases := []struct {
		name, body string
		want       []string
		leftOut    []string
	}{
		{"links and a submenu", headerNavBody, []string{
			"Menu -> page:23", "Order -> page:42", "  Custom cakes -> page:42", "  Gift boxes -> page:43", "  Catering -> page:30",
			"Visit us -> page:40", "Contact -> page:24", "Order online -> https://example.com/order",
		}, nil},
		{"page list: published pages by menu order then title, children nested", `<!-- wp:page-list /-->`, []string{
			"Home -> page:16", "Zebra -> page:10", "About -> page:11", "  Team -> page:12",
		}, nil},
		{"page list with items saved inside it, under a submenu", `<!-- wp:navigation-submenu {"label":"Pages","url":"#","kind":"custom"} -->
<!-- wp:page-list {"parentPageID":11} -->
<!-- wp:page-list-item {"id":12,"label":"Team","link":"https://old.example/about/team/"} /-->
<!-- /wp:page-list -->
<!-- /wp:navigation-submenu -->
<!-- wp:home-link {"label":"Start"} /-->`, []string{"Pages -> #", "  Team -> page:12", "Start -> https://old.example/"}, nil},
		{"other blocks are left out and named", `<!-- wp:home-link /-->
<!-- wp:navigation-link {"label":"<strong>News</strong> &amp; events","type":"category","id":3,"url":"https://old.example/category/news/","kind":"taxonomy","opensInNewTab":true} /-->
<!-- wp:search {"label":"Search","buttonText":"Search"} /-->
<!-- wp:social-links -->
<!-- wp:social-link {"url":"https://example.com/bakery","service":"instagram"} /-->
<!-- /wp:social-links -->
<!-- wp:core/navigation-link {"label":"Shop","url":"/shop/","kind":"custom"} /-->`, []string{
			"Home -> https://old.example/", "News & events -> https://old.example/category/news/ (new tab)", "Shop -> /shop/",
		}, []string{"search box", "social icons"}},
	}
	for _, c := range cases {
		items, leftOut := navigationItems(c.body, "n-", "https://old.example", pages)
		if got := menuShape(items); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: items\n got %q\nwant %q", c.name, got, c.want)
		}
		if !reflect.DeepEqual(leftOut, c.leftOut) {
			t.Errorf("%s: left out = %q, want %q", c.name, leftOut, c.leftOut)
		}
	}
}

func TestHeaderNavigation(t *testing.T) {
	cases := []struct {
		name, body string
		want       headerNav
	}{
		{"fallback (Twenty Twenty-Five as shipped)", `<!-- wp:group --><div><!-- wp:site-title {"level":0} /-->
<!-- wp:navigation {"overlayBackgroundColor":"base","layout":{"type":"flex","justifyContent":"right"}} /--></div><!-- /wp:group -->`, headerNav{Found: true}},
		{"a ref saved by the Site Editor", `<!-- wp:navigation {"ref":57,"overlayMenu":"never"} /-->`, headerNav{Found: true, Ref: "57"}},
		{"links typed into the block", `<!-- wp:navigation {"overlayMenu":"never"} -->
<!-- wp:navigation-link {"label":"Shop","url":"/shop/","kind":"custom"} /-->
<!-- /wp:navigation -->`, headerNav{Found: true, Inline: "\n" + `<!-- wp:navigation-link {"label":"Shop","url":"/shop/","kind":"custom"} /-->` + "\n"}},
		{"no navigation", `<!-- wp:site-title /-->`, headerNav{}},
	}
	for _, c := range cases {
		if got := headerNavigation(c.body); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// blockThemeSite is a REST site on a block theme: one classic menu left from
// an earlier classic theme, which a block theme does not show, and the
// navigation the header shows.
func blockThemeSite(theme string, navigation, header string) map[string]string {
	routes := restRoutes(map[string]string{
		"/wp/v2/themes": `[{"stylesheet":"` + theme + `","template":"` + theme + `","name":{"raw":"Theme ` + theme + `"},"is_block_theme":` +
			map[bool]string{true: "true", false: "false"}[theme != "astra"] + `}]`,
		"/wp/v2/menus":      `[{"id":2,"name":"Main","slug":"main","locations":[]}]`,
		"/wp/v2/menu-items": `[{"id":1,"title":{"rendered":"Home"},"url":"https://old.example/","parent":0,"menu_order":1,"type":"custom","object":"custom","object_id":1,"target":""}]`,
		"/wp/v2/navigation": navigation,
	})
	if header != "" {
		routes["/wp/v2/template-parts"] = header
	}
	routes["/wp/v2/types"] = `{"page":{"name":"Pages","slug":"page","rest_base":"pages","hierarchical":true}}`
	routes["/wp/v2/pages"] = `[{"id":23,"slug":"menu","status":"publish","type":"page","link":"https://old.example/menu/","title":{"rendered":"Menu"},"content":{"rendered":"","raw":""},"menu_order":0}]`
	return routes
}

const twoNavigations = `[
 {"id":4,"slug":"navigation","status":"publish","date_gmt":"2026-12-17T04:00:26","modified_gmt":"2026-12-17T15:32:17","title":{"raw":"Header navigation","rendered":"Header navigation"},"content":{"raw":` + "\"<!-- wp:navigation-link {\\\"label\\\":\\\"Menu\\\",\\\"type\\\":\\\"page\\\",\\\"id\\\":23,\\\"url\\\":\\\"https://old.example/menu/\\\",\\\"kind\\\":\\\"post-type\\\"} /-->\"" + `}},
 {"id":9,"slug":"footer-links","status":"publish","date_gmt":"2026-12-16T04:00:26","modified_gmt":"2026-12-16T04:00:26","title":{"raw":"Footer links","rendered":"Footer links"},"content":{"raw":"<!-- wp:navigation-link {\"label\":\"Privacy\",\"url\":\"/privacy/\",\"kind\":\"custom\"} /-->"}}
]`

func menuByID(d *Dump, id string) *Menu {
	for i := range d.Menus {
		if d.Menus[i].ID == id {
			return &d.Menus[i]
		}
	}
	return nil
}

func TestRESTBlockThemeHeaderShowsItsNavigation(t *testing.T) {
	header := `[{"slug":"header","area":"header","content":{"raw":"<!-- wp:navigation {\"overlayMenu\":\"mobile\"} /-->"}}]`
	d := newFormsSite(t, `"wp/v2"`, blockThemeSite("twentytwentyfive", twoNavigations, header)).load(t, true)
	nav, classic := menuByID(d, "navigation-4"), menuByID(d, "2")
	if nav == nil || classic == nil || len(d.Menus) != 3 {
		t.Fatalf("menus = %+v", d.Menus)
	}
	if want := []string{"Menu -> page:23"}; !reflect.DeepEqual(menuShape(nav.Items), want) || !nav.Block || nav.Name != "Header navigation" {
		t.Errorf("navigation = %+v", nav)
	}
	places := menuLocations(d.Menus)
	for i, m := range d.Menus {
		switch m.ID {
		case "navigation-4":
			if places[i].Location != menu.LocationHeader {
				t.Errorf("the newest navigation (WordPress's fallback for a header without ref) got %+v, want the header", places[i])
			}
		case "2":
			if places[i].Location != "" || places[i].Why != "not shown by the block theme" {
				t.Errorf("classic menu under a block theme got %+v, want no location", places[i])
			}
		case "navigation-9":
			if places[i].Location != menu.LocationFooter {
				t.Errorf("footer navigation got %+v, want the footer by its name", places[i])
			}
		}
	}

	// A header the owner saved in the Site Editor names its navigation.
	header = `[{"slug":"header","area":"header","content":{"raw":"<!-- wp:navigation {\"ref\":9} /-->"}}]`
	d = newFormsSite(t, `"wp/v2"`, blockThemeSite("twentytwentyfive", twoNavigations, header)).load(t, true)
	places = menuLocations(d.Menus)
	for i, m := range d.Menus {
		if (m.ID == "navigation-9") != (places[i].Location == menu.LocationHeader) {
			t.Errorf("header with ref 9: %s got %+v", m.ID, places[i])
		}
	}
}

func TestRESTClassicThemeLeavesNavigationOut(t *testing.T) {
	d := newFormsSite(t, `"wp/v2"`, blockThemeSite("astra", twoNavigations, "")).load(t, true)
	if len(d.Menus) != 1 || d.Menus[0].ID != "2" {
		t.Fatalf("menus = %+v, want the classic menu only", d.Menus)
	}
	if places := menuLocations(d.Menus); places[0].Location != menu.LocationHeader {
		t.Errorf("classic menu = %+v, want the header", places[0])
	}
	found := false
	for _, w := range d.Warnings {
		found = found || strings.Contains(w, `block theme menu "Header navigation", "Footer links" not imported: the active theme (Theme astra) does not show it`)
	}
	if !found {
		t.Errorf("warnings = %q", d.Warnings)
	}

	// WordPress's own first navigation (a lone page list) is not worth a warning.
	d = newFormsSite(t, `"wp/v2"`, blockThemeSite("astra", `[{"id":4,"status":"publish","title":{"raw":"Navigation"},"content":{"raw":"<!-- wp:page-list /-->"}}]`, "")).load(t, true)
	for _, w := range d.Warnings {
		if strings.Contains(w, "block theme menu") {
			t.Errorf("warning for a page list: %q", w)
		}
	}
}

func TestRESTBlockOnlySiteGetsItsPageList(t *testing.T) {
	routes := blockThemeSite("twentytwentyfive", `[{"id":4,"slug":"navigation","status":"publish","date_gmt":"2026-12-17T04:00:26","title":{"raw":"Navigation"},"content":{"raw":"<!-- wp:page-list /-->"}}]`,
		`[{"slug":"header","area":"header","content":{"raw":"<!-- wp:navigation /-->"}}]`)
	routes["/wp/v2/menus"] = `[]`
	d := newFormsSite(t, `"wp/v2"`, routes).load(t, true)
	if len(d.Menus) != 1 {
		t.Fatalf("menus = %+v", d.Menus)
	}
	if want := []string{"Menu -> page:23"}; !reflect.DeepEqual(menuShape(d.Menus[0].Items), want) {
		t.Errorf("items = %q, want %q", menuShape(d.Menus[0].Items), want)
	}
	if places := menuLocations(d.Menus); places[0].Location != menu.LocationHeader {
		t.Errorf("place = %+v, want the header", places[0])
	}
}

// wxrWithMenus is an export with a classic menu changed at classicAt and a
// navigation post changed at navAt.
func wxrWithMenus(classicAt, navAt, navBody string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>Bakery</title><wp:base_site_url>https://old.example</wp:base_site_url><wp:base_blog_url>https://old.example</wp:base_blog_url>
<wp:term><wp:term_id>2</wp:term_id><wp:term_taxonomy>nav_menu</wp:term_taxonomy><wp:term_slug>main</wp:term_slug><wp:term_name><![CDATA[Main]]></wp:term_name></wp:term>
<item><title>Menu</title><link>https://old.example/menu/</link><content:encoded><![CDATA[<p>Prices.</p>]]></content:encoded>
 <wp:post_id>23</wp:post_id><wp:post_name>menu</wp:post_name><wp:status>publish</wp:status><wp:post_parent>0</wp:post_parent><wp:menu_order>0</wp:menu_order><wp:post_type>page</wp:post_type></item>
<item><title>Home</title><link>https://old.example/?p=50</link><content:encoded><![CDATA[]]></content:encoded>
 <wp:post_id>50</wp:post_id><wp:post_modified_gmt>` + classicAt + `</wp:post_modified_gmt><wp:status>publish</wp:status><wp:menu_order>1</wp:menu_order><wp:post_type>nav_menu_item</wp:post_type>
 <category domain="nav_menu" nicename="main"><![CDATA[Main]]></category>
 <wp:postmeta><wp:meta_key>_menu_item_type</wp:meta_key><wp:meta_value><![CDATA[custom]]></wp:meta_value></wp:postmeta>
 <wp:postmeta><wp:meta_key>_menu_item_url</wp:meta_key><wp:meta_value><![CDATA[https://old.example/]]></wp:meta_value></wp:postmeta></item>
<item><title><![CDATA[Header navigation]]></title><link>https://old.example/navigation/</link><content:encoded><![CDATA[` + navBody + `]]></content:encoded>
 <wp:post_id>4</wp:post_id><wp:post_date_gmt>2026-12-17 04:00:26</wp:post_date_gmt><wp:post_modified_gmt>` + navAt + `</wp:post_modified_gmt><wp:post_name>navigation</wp:post_name><wp:status>publish</wp:status><wp:post_type>wp_navigation</wp:post_type></item>
</channel></rss>`
}

func TestWXRNavigationMenus(t *testing.T) {
	link := `<!-- wp:navigation-link {"label":"Menu","type":"page","id":23,"url":"https://old.example/menu/","kind":"post-type"} /-->`
	parse := func(t *testing.T, x string) *Dump {
		t.Helper()
		d, err := ParseWXR(strings.NewReader(x), WXROptions{})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	header := func(d *Dump) string {
		for i, p := range menuLocations(d.Menus) {
			if p.Location == menu.LocationHeader {
				return d.Menus[i].ID
			}
		}
		return ""
	}
	warned := func(d *Dump, part string) bool {
		for _, w := range d.Warnings {
			if strings.Contains(w, part) {
				return true
			}
		}
		return false
	}

	// The navigation was saved after the classic menu: taken to be the one in use.
	d := parse(t, wxrWithMenus("2026-12-17 04:05:00", "2026-12-17 15:32:17", link))
	if header(d) != "navigation-4" || len(d.Menus) != 2 || !warned(d, `the block theme menu "Header navigation" was changed after the classic menu "Main"`) {
		t.Errorf("newer navigation: header %q, menus %+v, warnings %q", header(d), d.Menus, d.Warnings)
	}
	if nav := menuByID(d, "navigation-4"); nav == nil || !reflect.DeepEqual(menuShape(nav.Items), []string{"Menu -> page:23"}) {
		t.Errorf("navigation = %+v", nav)
	}

	// The classic menu was saved last: it stays in the header, the navigation is kept without a place.
	d = parse(t, wxrWithMenus("2026-12-18 09:00:00", "2026-12-17 15:32:17", link))
	if header(d) != "main" || len(d.Menus) != 2 || !warned(d, `the classic menu "Main" was changed after the block theme menu "Header navigation"`) {
		t.Errorf("newer classic menu: header %q, menus %+v, warnings %q", header(d), d.Menus, d.Warnings)
	}

	// WordPress's own page list never beats a menu somebody made.
	d = parse(t, wxrWithMenus("2026-12-17 04:05:00", "2026-12-17 15:32:17", `<!-- wp:page-list /-->`))
	if header(d) != "main" || len(d.Menus) != 1 || warned(d, "block theme menu") {
		t.Errorf("page list beside a classic menu: header %q, menus %+v, warnings %q", header(d), d.Menus, d.Warnings)
	}

	// A site that only ever had a block theme: its navigation is the menu.
	x := wxrWithMenus("", "2026-12-17 15:32:17", `<!-- wp:page-list /-->`)
	x = x[:strings.Index(x, "<item><title>Home</title>")] + x[strings.Index(x, "<item><title><![CDATA[Header"):]
	d = parse(t, x)
	if header(d) != "navigation-4" || len(d.Menus) != 1 || !reflect.DeepEqual(menuShape(d.Menus[0].Items), []string{"Menu -> page:23"}) {
		t.Errorf("block-only export: header %q, menus %+v", header(d), d.Menus)
	}
}
