package wpimport

import (
	"fmt"
	"sort"
	"strconv"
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
	Name          string         `json:"name"`
	Location      string         `json:"location,omitempty"`       // header, footer, sidebar; "" for none
	Why           string         `json:"why,omitempty"`            // why it got none, e.g. "mobile menu"
	LayoutRemoved []string       `json:"layout_removed,omitempty"` // mega-menu layout items left out
	Items         int            `json:"items,omitempty"`
	From          string         `json:"from,omitempty"`        // WordPress location that earned Location
	Held          bool           `json:"held,omitempty"`        // Location is kept from an earlier import
	Mega          []string       `json:"mega,omitempty"`        // plugins whose mega-menu layout was skipped
	MegaUnread    map[string]int `json:"mega_unread,omitempty"` // plugin -> items with unrecognised settings
	Block         bool           `json:"block,omitzero"`        // a block theme navigation menu
	LeftOut       []string       `json:"left_out,omitempty"`    // navigation blocks that are not links (search box)
}

func locationLabel(loc string) string {
	switch loc {
	case "":
		return ""
	case menu.LocationHeader:
		return "Main navigation"
	case menu.LocationFooter:
		return "Footer"
	case menu.LocationSidebar:
		return "Sidebar"
	}
	return strings.ToUpper(loc[:1]) + loc[1:]
}

// menuLocationText is the Location cell of a menu: where it went, or "none".
func menuLocationText(p MenuPlacement) string {
	if p.Location == "" {
		return "none"
	}
	text := locationLabel(p.Location)
	switch {
	case p.Held:
		text += " (from an earlier import)"
	case p.From != "" && normMenuName(p.From) != p.Location:
		text += " (was " + p.From + ")"
	}
	return text
}

// menuNotes are the reasons and caveats that follow the location.
func menuNotes(p MenuPlacement) []string {
	var notes []string
	if p.Why != "" {
		notes = append(notes, p.Why)
	}
	if p.Block {
		notes = append(notes, "block theme navigation")
	}
	if len(p.LeftOut) > 0 {
		notes = append(notes, "left out: "+strings.Join(p.LeftOut, ", "))
	}
	for _, plugin := range p.Mega {
		notes = append(notes, "mega-menu layout skipped ("+plugin+"), links kept flat")
	}
	unread := make([]string, 0, len(p.MegaUnread))
	for plugin := range p.MegaUnread {
		unread = append(unread, plugin)
	}
	sort.Strings(unread)
	for _, plugin := range unread {
		notes = append(notes, fmt.Sprintf("%s settings not recognised on %s, imported as plain links", plugin, plural(p.MegaUnread[plugin], "item", "items")))
	}
	return notes
}

func menuLocationCell(p MenuPlacement) string {
	text := menuLocationText(p)
	if notes := menuNotes(p); len(notes) > 0 {
		text += ": " + strings.Join(notes, "; ")
	}
	return text
}

func menuSection(m *MenuResult) ReportSection {
	placed := 0
	for _, p := range m.Menus {
		if p.Location != "" {
			placed++
		}
	}
	sec := ReportSection{Title: "Menus", Summary: fmt.Sprintf("%s imported, %d placed in a theme location.", plural(len(m.Menus), "menu", "menus"), placed)}
	tbl := &ReportTable{Caption: "Imported menus", Columns: []string{"Menu", "Items", "Location"}}
	for _, p := range m.Menus {
		cell := menuLocationCell(p)
		status := LineImported
		if p.Location != "" {
			status = LineMapped
		}
		sec.Lines = append(sec.Lines, ReportLine{Status: status, Label: p.Name, Detail: cell})
		items := "--"
		if p.Items > 0 {
			items = strconv.Itoa(p.Items)
		}
		tbl.Rows = append(tbl.Rows, ReportRow{Head: p.Name, Cells: []ReportCell{{Label: "Items", Text: items}, {Label: "Location", Text: cell}}})
	}
	sec.Table = tbl
	for _, p := range m.Menus {
		if n := len(p.LayoutRemoved); n > 0 {
			sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: fmt.Sprintf("%s: %s removed (%s); their links moved up",
				p.Name, plural(n, "mega-menu layout item", "mega-menu layout items"), listCapped(p.LayoutRemoved, maxListedLayout))})
		}
	}
	return sec
}
