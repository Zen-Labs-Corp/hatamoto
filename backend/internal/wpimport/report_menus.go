package wpimport

import (
	"fmt"
	"strings"

	"hatamoto.dev/core/internal/menu"
)

// maxListedLayout is how many removed layout items a menu note names.
const maxListedLayout = 10

// MenuResult is what the menus step did.
type MenuResult struct {
	Menus []MenuPlacement `json:"menus"`
}

// MenuPlacement is one imported menu.
type MenuPlacement struct {
	Name          string   `json:"name"`
	Location      string   `json:"location,omitempty"`       // header, footer, sidebar; "" for none
	Why           string   `json:"why,omitempty"`            // why it got none, e.g. "mobile menu"
	LayoutRemoved []string `json:"layout_removed,omitempty"` // mega-menu layout items left out
}

func locationLabel(loc string) string {
	switch loc {
	case menu.LocationHeader:
		return "Header"
	case menu.LocationFooter:
		return "Footer"
	case menu.LocationSidebar:
		return "Sidebar"
	}
	return strings.ToUpper(loc[:1]) + loc[1:]
}

func menuSection(m *MenuResult) ReportSection {
	placed := 0
	for _, p := range m.Menus {
		if p.Location != "" {
			placed++
		}
	}
	sec := ReportSection{Title: "Menus", Summary: fmt.Sprintf("%s, %d with a location", plural(len(m.Menus), "menu", "menus"), placed)}
	for _, p := range m.Menus {
		if p.Location != "" {
			sec.Lines = append(sec.Lines, ReportLine{Status: LineMapped, Label: p.Name, Detail: locationLabel(p.Location)})
			continue
		}
		d := "no location"
		if p.Why != "" {
			d += ": " + p.Why
		}
		sec.Lines = append(sec.Lines, ReportLine{Status: LineImported, Label: p.Name, Detail: d})
	}
	for _, p := range m.Menus {
		if n := len(p.LayoutRemoved); n > 0 {
			sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: fmt.Sprintf("%s: %s removed (%s); their links moved up",
				p.Name, plural(n, "mega-menu layout item", "mega-menu layout items"), listCapped(p.LayoutRemoved, maxListedLayout))})
		}
	}
	return sec
}
