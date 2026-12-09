package wpimport

import (
	"reflect"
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
		// a valid array without the key is not rescued by a pair inside another value
		{`a:1:{s:4:"note";s:23:"` + `"quadmenu";s:6:"column"` + `";}`, ""},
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

func TestFlattenLayout(t *testing.T) {
	link := func(id, parent string) MenuItem { return MenuItem{ID: id, Title: "L" + id, ParentID: parent} }
	lay := func(id, parent, title, kind string) MenuItem {
		return MenuItem{ID: id, Title: title, ParentID: parent, Layout: kind}
	}
	pairs := func(items []MenuItem) []string {
		var out []string
		for _, it := range items {
			out = append(out, it.ID+"<"+it.ParentID)
		}
		return out
	}
	for _, c := range []struct {
		name       string
		in         []MenuItem
		kept, gone []string
	}{
		{"top-level column", []MenuItem{lay("1", "", "Column", "column"), link("2", "1"), link("3", "1")},
			[]string{"2<", "3<"}, []string{"Column"}},
		{"link under column under link", []MenuItem{link("1", ""), lay("2", "1", "Column", "column"), link("3", "2")},
			[]string{"1<", "3<1"}, []string{"Column"}},
		{"climbs all layout levels", []MenuItem{link("1", ""), lay("2", "1", "Row", "column"), lay("3", "2", "Column", "column"), link("4", "3")},
			[]string{"1<", "4<1"}, []string{"Row", "Column"}},
		{"widget without title", []MenuItem{lay("1", "", "Column", "column"), lay("2", "1", "Image", "widget"), link("3", "1")},
			[]string{"3<"}, []string{"Column", "Image"}},
		{"missing parent untouched", []MenuItem{link("1", "99")}, []string{"1<99"}, nil},
		{"cycle keeps the parent", []MenuItem{lay("1", "2", "A", "column"), lay("2", "1", "B", "column"), link("3", "1")},
			[]string{"3<1"}, []string{"A", "B"}},
		{"no layout items", []MenuItem{link("1", ""), link("2", "1")}, []string{"1<", "2<1"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			kept, gone := flattenLayout(c.in)
			if got := pairs(kept); !reflect.DeepEqual(got, c.kept) {
				t.Errorf("kept = %v, want %v", got, c.kept)
			}
			if !reflect.DeepEqual(gone, c.gone) {
				t.Errorf("removed = %v, want %v", gone, c.gone)
			}
		})
	}
}
