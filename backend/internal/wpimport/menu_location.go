package wpimport

import (
	"strings"
	"unicode"

	"hatamoto.dev/core/internal/menu"
)

// menuPlace is where one imported menu goes.
type menuPlace struct {
	Location string // menu.LocationHeader/Footer/Sidebar, "" for none
	Why      string // "mobile menu" when a mobile menu is kept off every location
}

var exactHeader = map[string]bool{
	"main menu": true, "main": true, "primary": true, "primary menu": true,
	"header": true, "header menu": true, "top menu": true,
}

// menuLocations decides the location of every menu at once, in export order:
// a mobile menu gets none; footer and sidebar by name; the header goes to the
// first menu with an exact header name, slug or location, else to the first
// partial match. Each location goes to one menu at most, the first.
func menuLocations(menus []Menu) []menuPlace {
	out := make([]menuPlace, len(menus))
	taken := map[string]bool{}
	give := func(i int, loc string) {
		if !taken[loc] {
			taken[loc] = true
			out[i].Location = loc
		}
	}
	tier := make([]int, len(menus)) // 3 explicit location, 2 exact, 1 partial, 0 not a header candidate
	for i, m := range menus {
		probe := strings.ToLower(m.Location + " " + m.Slug + " " + m.Name)
		switch {
		case hasWord(m.Slug+" "+m.Name, "mobile"):
			out[i].Why = "mobile menu"
		case strings.Contains(probe, "footer"):
			give(i, menu.LocationFooter)
		case strings.Contains(probe, "sidebar"):
			give(i, menu.LocationSidebar)
		default:
			tier[i] = headerTier(m)
		}
	}
	best := 0
	for i, t := range tier {
		if t > tier[best] {
			best = i
		}
	}
	if len(menus) > 0 && tier[best] > 0 {
		give(best, menu.LocationHeader)
	}
	for i, m := range menus { // a mobile location keeps a menu off the header only
		if out[i].Location == "" && hasWord(m.Location, "mobile") {
			out[i].Why = "mobile menu"
		}
	}
	return out
}

// normMenuName lowercases s, turns '-' and '_' into spaces and squeezes blanks.
func normMenuName(s string) string {
	s = strings.NewReplacer("-", " ", "_", " ").Replace(strings.ToLower(s))
	return strings.Join(strings.Fields(s), " ")
}

// headerTier is 3 when the explicit WordPress location of m (REST source) is a
// header one, 2 when a name or slug is an exact header name, 1 when one of
// their words is primary, main, header, top or desktop, else 0. A mobile
// location is no header evidence.
func headerTier(m Menu) int {
	if !hasWord(m.Location, "mobile") && (exactHeader[normMenuName(m.Location)] || hasHeaderWord(m.Location)) {
		return 3
	}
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
