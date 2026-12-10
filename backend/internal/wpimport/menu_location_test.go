package wpimport

import (
	"reflect"
	"testing"
)

func TestMenuLocations(t *testing.T) {
	m := func(name, slug, loc string) Menu { return Menu{Name: name, Slug: slug, Location: loc} }
	hdr, none := menuPlace{Location: "header"}, menuPlace{}
	mobile := menuPlace{Why: "mobile menu"}
	for _, c := range []struct {
		name string
		in   []Menu
		want []menuPlace
	}{
		{"main then mobile", []Menu{m("Main Menu", "main-menu", ""), m("Mobile main menu", "mobile-main-menu", "")}, []menuPlace{hdr, mobile}},
		{"mobile then main", []Menu{m("Mobile main menu", "mobile-main-menu", ""), m("Main Menu", "main-menu", "")}, []menuPlace{mobile, hdr}},
		{"exact beats partial", []Menu{m("Main navigation", "main-navigation", ""), m("Primary", "primary", "")}, []menuPlace{none, hdr}},
		{"tie goes to the first", []Menu{m("Main", "main", ""), m("Primary", "primary", "")}, []menuPlace{hdr, none}},
		{"mobile alone", []Menu{m("Mobile menu", "mobile-menu", "")}, []menuPlace{mobile}},
		{"footer first only", []Menu{m("Footer", "footer", ""), m("Footer links", "footer-links", "")},
			[]menuPlace{{Location: "footer"}, none}},
		{"sidebar", []Menu{m("Sidebar", "sidebar", "")}, []menuPlace{{Location: "sidebar"}}},
		{"desktop is a header", []Menu{m("Desktop menu", "desktop-menu", "")}, []menuPlace{hdr}},
		{"desktop and mobile", []Menu{m("Desktop Menu", "desktop-menu", ""), m("Mobile Menu", "mobile-menu", "")}, []menuPlace{hdr, mobile}},
		{"automobile is not mobile", []Menu{m("Automobile main menu", "automobile-main-menu", "")}, []menuPlace{hdr}},
		{"explicit location beats a name", []Menu{m("Main Menu", "main-menu", ""), m("Site navigation", "site-nav", "primary")}, []menuPlace{none, hdr}},
		{"mobile location keeps the main menu", []Menu{m("Main Menu", "main-menu", "mobile_menu")}, []menuPlace{hdr}},
		{"mobile location, other menu wins", []Menu{m("Menu 1", "menu-1", "mobile_menu"), m("Main Menu", "main-menu", "primary")}, []menuPlace{mobile, hdr}},
		{"rest location", []Menu{m("Menu 1", "menu-1", "primary")}, []menuPlace{hdr}},
		{"rest mobile location", []Menu{m("Menu 1", "menu-1", "mobile-menu")}, []menuPlace{mobile}},
		{"avada top bar first", []Menu{m("Contact bar", "contact-bar", "top_navigation"), m("Site links", "site-links", "main_navigation")}, []menuPlace{none, hdr}},
		{"flatsome top bar first", []Menu{m("Account links", "account-links", "top_bar_nav"), m("Shop menu", "shop-menu", "primary")}, []menuPlace{none, hdr}},
		{"astra header bars first", []Menu{m("Above bar", "above-bar", "above_header_menu"), m("Below bar", "below-bar", "below_header_menu"), m("Site links", "site-links", "primary")}, []menuPlace{none, none, hdr}},
		{"weak location beats a name", []Menu{m("Main Menu", "main-menu", ""), m("Contact bar", "contact-bar", "top_bar_nav")}, []menuPlace{none, hdr}},
		{"empty", nil, []menuPlace{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := menuLocations(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
