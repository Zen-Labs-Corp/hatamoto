package wpimport

import (
	"strings"
	"unicode"

	"hatamoto.dev/core/internal/menu"
)

// menuPlace is where one imported menu goes.
type menuPlace struct {
	Location string // menu.LocationHeader/Footer/Sidebar, "" for none
	From     string // the WordPress location that earned Location ("top-menu"), "" when chosen by name
	Why      string // "mobile menu" when a mobile menu is kept off every location
}

var exactHeader = map[string]bool{
	"main menu": true, "main": true, "primary": true, "primary menu": true,
	"header": true, "header menu": true, "top menu": true,
}

// menuLocations decides the location of every menu at once, in export order:
// a menu the old site does not show (Menu.NotShown) gets none; the menu a
// block theme shows in its header takes the header; a mobile menu gets none; a menu with an explicit header location (REST
// source) is a header candidate whatever its other words say; footer and
// sidebar by location, slug or name; the header goes to the best candidate, the
// first on a tie, else to the first partial name match. Each location goes to
// one menu at most, the first. A candidate that lost the header can still take
// the footer or sidebar its own words name, when free.
func menuLocations(menus []Menu) []menuPlace {
	out := make([]menuPlace, len(menus))
	taken := map[string]bool{}
	give := func(i int, loc, from string) bool {
		if taken[loc] {
			return false
		}
		taken[loc] = true
		out[i].Location, out[i].From = loc, from
		return true
	}
	tier := make([]int, len(menus)) // 5 shown in the header, 4 primary location, 3 other header location, 2 exact, 1 partial, 0 not a header candidate
	from := make([]string, len(menus))
	for i, m := range menus {
		if m.NotShown != "" {
			out[i].Why = m.NotShown
			continue
		}
		if m.Shown == menu.LocationHeader {
			tier[i] = 5
			continue
		}
		if hasWord(m.Slug+" "+m.Name, "mobile") {
			out[i].Why = "mobile menu"
			continue
		}
		if tier[i], from[i] = locationTier(m); tier[i] > 0 {
			continue
		}
		if loc, f := sideLocation(m); loc != "" {
			give(i, loc, f)
			continue
		}
		tier[i] = nameTier(m)
	}
	best := 0
	for i, t := range tier {
		if t > tier[best] {
			best = i
		}
	}
	if len(menus) > 0 && tier[best] > 0 {
		give(best, menu.LocationHeader, from[best])
	}
	for i, m := range menus { // a lost explicit header location: footer or sidebar, when free
		if tier[i] >= 3 && out[i].Location == "" {
			if loc, f := sideLocation(m); loc != "" {
				give(i, loc, f)
			}
		}
	}
	for i, m := range menus { // a mobile location keeps a menu off the header only
		if out[i].Location == "" && out[i].Why == "" && hasWord(strings.Join(m.Locations, " "), "mobile") {
			out[i].Why = "mobile menu"
		}
	}
	return out
}

// sideLocation is the footer or sidebar a menu's locations, slug or name
// name, and the WordPress location that says so ("" when the slug or name does).
func sideLocation(m Menu) (loc, from string) {
	for _, w := range []struct{ word, loc string }{{"footer", menu.LocationFooter}, {"sidebar", menu.LocationSidebar}} {
		for _, l := range m.Locations {
			if strings.Contains(strings.ToLower(l), w.word) {
				return w.loc, l
			}
		}
		if strings.Contains(strings.ToLower(m.Slug+" "+m.Name), w.word) {
			return w.loc, ""
		}
	}
	return "", ""
}

// normMenuName lowercases s, turns '-' and '_' into spaces and squeezes blanks.
func normMenuName(s string) string {
	s = strings.NewReplacer("-", " ", "_", " ").Replace(strings.ToLower(s))
	return strings.Join(strings.Fields(s), " ")
}

// locationTier is 4 when an explicit WordPress location of m (REST source) is a
// primary header one (primary, main_navigation, header_menu, top-menu,
// menu-1...), 3 when one only holds a header word beside a secondary one
// (top_bar_nav, above_header_menu), else 0, with that location (the first on a
// tie). A mobile location, and one that says footer or sidebar, is no header
// evidence.
func locationTier(m Menu) (int, string) {
	best, from := 0, ""
	for _, l := range m.Locations {
		low := strings.ToLower(l)
		if hasWord(l, "mobile") || strings.Contains(low, "footer") || strings.Contains(low, "sidebar") {
			continue
		}
		t := 0
		switch {
		case exactHeader[normMenuName(l)] || isPrimaryLocation(l):
			t = 4
		case hasHeaderWord(l):
			t = 3
		}
		if t > best {
			best, from = t, l
		}
	}
	return best, from
}

// nameTier is 2 when the name or slug of m is an exact header name, 1 when one
// of their words is primary, main, header, top or desktop, else 0.
func nameTier(m Menu) int {
	for _, s := range []string{m.Slug, m.Name} {
		if exactHeader[normMenuName(s)] {
			return 2
		}
	}
	if hasHeaderWord(m.Slug + " " + m.Name) {
		return 1
	}
	return 0
}

// isPrimaryLocation reports whether every word of loc is a plain navigation
// word and one of them names the header: main_navigation, primary_menu, menu-1.
func isPrimaryLocation(loc string) bool {
	header := normMenuName(loc) == "menu 1"
	for _, w := range words(loc) {
		switch w {
		case "primary", "main", "header", "desktop":
			header = true
		case "menu", "nav", "navigation", "1":
		default:
			return false
		}
	}
	return header
}

func hasHeaderWord(s string) bool {
	for _, w := range words(s) {
		switch w {
		case "primary", "main", "header", "top", "desktop":
			return true
		}
	}
	return false
}

// words splits s into lowercase letter and digit runs.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// hasWord reports whether word is one of the words of s.
func hasWord(s, word string) bool {
	for _, w := range words(s) {
		if w == word {
			return true
		}
	}
	return false
}
