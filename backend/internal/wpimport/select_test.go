package wpimport

import "testing"

func TestSelectionApply(t *testing.T) {
	mk := func() *Dump {
		return &Dump{
			Items: []Item{
				{ID: "1", Type: "post", Status: wpPublish}, {ID: "2", Type: "post", Status: wpDraft}, {ID: "3", Type: "page", Status: wpPublish},
				{ID: "4", Type: "page", Status: wpPrivate}, {ID: "5", Type: "portfolio", Status: wpPublish}, {ID: "6", Type: "post", Status: wpPublish, Protected: true},
			},
			Menus:   []Menu{{ID: "m"}},
			OldURLs: []string{"/a"},
		}
	}
	ids := func(d *Dump) string {
		s := ""
		for _, it := range d.Items {
			s += it.ID
		}
		return s
	}
	d := mk()
	AllSelected().Apply(d)
	if ids(d) != "123456" || len(d.Menus) != 1 {
		t.Errorf("all: %s", ids(d))
	}
	d = mk()
	Selection{Types: []string{"post", "page"}, Drafts: false, Menus: false}.Apply(d)
	if ids(d) != "13" || len(d.Menus) != 0 || len(d.OldURLs) != 1 {
		t.Errorf("no drafts: %s menus=%d urls=%d", ids(d), len(d.Menus), len(d.OldURLs))
	}
	d = mk()
	Selection{Types: []string{"portfolio"}, Drafts: true, Menus: true}.Apply(d)
	if ids(d) != "5" {
		t.Errorf("one type: %s", ids(d))
	}
	d = mk()
	Selection{Types: []string{}, Drafts: true}.Apply(d)
	if ids(d) != "" {
		t.Errorf("no types: %s", ids(d))
	}
}

func TestSelectionDefaultOffTypesAndWooPages(t *testing.T) {
	mk := func() *Dump {
		return &Dump{
			Items: []Item{
				{ID: "1", Type: "post", Status: wpPublish}, {ID: "2", Type: "page", Status: wpPublish},
				{ID: "3", Type: "3d-flip-book", Status: wpPublish}, {ID: "4", Type: "portfolio", Status: wpPublish},
			},
			Detect:   Detection{CustomTypes: []CustomType{{Slug: "3d-flip-book"}, {Slug: "portfolio"}}},
			WooPages: []Item{{ID: "9", Type: "page", Status: wpPublish, Link: "https://example.com/cart/"}},
			OldURLs:  []string{"https://example.com/about/"},
		}
	}
	slugs := func(d *Dump) string {
		s := ""
		for _, ct := range d.Detect.CustomTypes {
			s += ct.Slug + ","
		}
		return s
	}
	d := mk()
	AllSelected().Apply(d)
	if got := typesOf(d); got["3d-flip-book"] != 0 || got["portfolio"] != 1 || slugs(d) != "portfolio," || len(d.WooPages) != 1 || len(d.OldURLs) != 1 {
		t.Errorf("all: types %v, custom %s, woo %d, urls %v", got, slugs(d), len(d.WooPages), d.OldURLs)
	}
	d = mk()
	Selection{Types: []string{"post", "page", "3d-flip-book"}, WooPages: true}.Apply(d)
	got := typesOf(d)
	if got["3d-flip-book"] != 1 || got["portfolio"] != 0 || got["page"] != 2 || slugs(d) != "3d-flip-book," || len(d.OldURLs) != 2 || d.OldURLs[1] != "https://example.com/cart/" {
		t.Errorf("explicit: types %v, custom %s, urls %v", got, slugs(d), d.OldURLs)
	}
}
