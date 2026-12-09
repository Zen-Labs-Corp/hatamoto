package wpimport

import (
	"strings"
	"testing"
)

func TestQuadMenuLayout(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`a:1:{s:8:"quadmenu";s:6:"column";}`, "column"},
		{`a:2:{s:8:"quadmenu";s:6:"widget";s:5:"width";s:1:"3";}`, "widget"},
		{`a:1:{s:8:"quadmenu";s:4:"mega";}`, ""},
		{``, ""},
		{`a:9:{s:8:"quadmenu";s:6:"column";`, "column"},
		{`garbage`, ""},
	} {
		if got := quadMenuLayout(c.in); got != c.want {
			t.Errorf("quadMenuLayout(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseWXRQuadMenuLayout(t *testing.T) {
	head := sampleWXR[:strings.Index(sampleWXR, "<item>")]
	item := func(id, title, url, parent, meta string) string {
		return `<item><title>` + title + `</title><wp:post_id>` + id + `</wp:post_id><wp:status>publish</wp:status><wp:post_type>nav_menu_item</wp:post_type>
  <category domain="nav_menu" nicename="main"><![CDATA[Main]]></category>
  <wp:postmeta><wp:meta_key>_menu_item_type</wp:meta_key><wp:meta_value>custom</wp:meta_value></wp:postmeta>
  <wp:postmeta><wp:meta_key>_menu_item_url</wp:meta_key><wp:meta_value>` + url + `</wp:meta_value></wp:postmeta>
  <wp:postmeta><wp:meta_key>_menu_item_menu_item_parent</wp:meta_key><wp:meta_value>` + parent + `</wp:meta_value></wp:postmeta>
  <wp:postmeta><wp:meta_key>_menu_item_quadmenu</wp:meta_key><wp:meta_value><![CDATA[` + meta + `]]></wp:meta_value></wp:postmeta></item>`
	}
	x := head + item("31", "Column", "#column", "0", `a:1:{s:8:"quadmenu";s:6:"column";}`) +
		item("32", "Image", "", "31", `a:1:{s:8:"quadmenu";s:6:"widget";}`) +
		item("33", "Services", "https://old.example/services/", "31", `a:1:{s:8:"quadmenu";s:4:"item";}`) +
		"</channel></rss>"
	d, err := ParseWXR(strings.NewReader(x), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Menus) != 1 || len(d.Menus[0].Items) != 3 {
		t.Fatalf("menus = %+v", d.Menus)
	}
	for i, want := range []struct{ layout, parent string }{{"column", ""}, {"widget", "31"}, {"", "31"}} {
		it := d.Menus[0].Items[i]
		if it.Layout != want.layout || it.ParentID != want.parent {
			t.Errorf("item %d (%s): layout %q parent %q, want %+v", i, it.Title, it.Layout, it.ParentID, want)
		}
	}
}
