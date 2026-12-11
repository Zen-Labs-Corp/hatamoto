package wpimport

import (
	"reflect"
	"testing"
)

func TestMenuLocations(t *testing.T) {
	m := func(name, slug, loc string) Menu {
		if loc == "" {
			return Menu{Name: name, Slug: slug}
		}
		return Menu{Name: name, Slug: slug, Locations: []string{loc}}
	}
	ml := func(name, slug string, locs ...string) Menu { return Menu{Name: name, Slug: slug, Locations: locs} }
	hdr, none := menuPlace{Location: "header"}, menuPlace{}
	hdrFrom := func(from string) menuPlace { return menuPlace{Location: "header", From: from} }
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
		{"explicit location beats a name", []Menu{m("Main Menu", "main-menu", ""), m("Site navigation", "site-nav", "primary")}, []menuPlace{none, hdrFrom("primary")}},
		{"mobile location keeps the main menu", []Menu{m("Main Menu", "main-menu", "mobile_menu")}, []menuPlace{hdr}},
		{"mobile location, other menu wins", []Menu{m("Menu 1", "menu-1", "mobile_menu"), m("Main Menu", "main-menu", "primary")}, []menuPlace{mobile, hdrFrom("primary")}},
		{"rest location", []Menu{m("Menu 1", "menu-1", "primary")}, []menuPlace{hdrFrom("primary")}},
		{"rest mobile location", []Menu{m("Menu 1", "menu-1", "mobile-menu")}, []menuPlace{mobile}},
		{"avada top bar first", []Menu{m("Contact bar", "contact-bar", "top_navigation"), m("Site links", "site-links", "main_navigation")}, []menuPlace{none, hdrFrom("main_navigation")}},
		{"flatsome top bar first", []Menu{m("Account links", "account-links", "top_bar_nav"), m("Shop menu", "shop-menu", "primary")}, []menuPlace{none, hdrFrom("primary")}},
		{"astra header bars first", []Menu{m("Above bar", "above-bar", "above_header_menu"), m("Below bar", "below-bar", "below_header_menu"), m("Site links", "site-links", "primary")}, []menuPlace{none, none, hdrFrom("primary")}},
		{"weak location beats a name", []Menu{m("Main Menu", "main-menu", ""), m("Contact bar", "contact-bar", "top_bar_nav")}, []menuPlace{none, hdrFrom("top_bar_nav")}},
		{"top-menu alone", []Menu{m("Links", "links", "top-menu")}, []menuPlace{hdrFrom("top-menu")}},
		{"top-menu beats a name", []Menu{m("Main Menu", "main-menu", ""), m("Links", "links", "top-menu")}, []menuPlace{none, hdrFrom("top-menu")}},
		{"top-menu beats top_navigation", []Menu{m("Contact bar", "contact-bar", "top_navigation"), m("Links", "links", "top-menu")}, []menuPlace{none, hdrFrom("top-menu")}},
		{"second location is the header", []Menu{ml("Links", "links", "footer-menu", "top-menu")}, []menuPlace{hdrFrom("top-menu")}},
		{"header location beats a footer name", []Menu{ml("Footer links", "footer-links", "primary")}, []menuPlace{hdrFrom("primary")}},
		{"primary beats footer location of the same menu", []Menu{ml("Links", "links", "primary", "footer")}, []menuPlace{hdrFrom("primary")}},
		{"lost header falls back to its footer location", []Menu{ml("Main", "main", "primary"), ml("Links", "links", "primary", "footer")},
			[]menuPlace{hdrFrom("primary"), {Location: "footer", From: "footer"}}},
		{"dedicated footer menu keeps the footer", []Menu{ml("Main", "main", "primary"), m("Footer", "footer", ""), ml("Links", "links", "primary", "footer")},
			[]menuPlace{hdrFrom("primary"), {Location: "footer"}, none}},
		{"later dedicated footer menu keeps the footer", []Menu{ml("Main", "main", "primary"), ml("Links", "links", "primary", "footer"), m("Footer", "footer", "")},
			[]menuPlace{hdrFrom("primary"), none, {Location: "footer"}}},
		{"multi-location mobile", []Menu{ml("Links", "links", "mobile_menu", "handheld")}, []menuPlace{mobile}},
		{"empty", nil, []menuPlace{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := menuLocations(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
