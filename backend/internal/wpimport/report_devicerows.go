package wpimport

import "fmt"

// DeviceRowsResult lists the pages with rows shown on one device only. The rows
// are kept in the page and hidden on the other device by the core hm-hide-*
// classes.
type DeviceRowsResult struct {
	Pages []DeviceRowsPage `json:"pages,omitempty"`
}

// DeviceRowsPage is one such page: titles, paths and a row count only.
type DeviceRowsPage struct {
	Title string `json:"title,omitempty"`
	Path  string `json:"path,omitempty"`
	Rows  int    `json:"rows,omitempty"`
}

// recordDeviceRows adds a page to the report (pass 1 only); it does nothing
// when the body had no device-only row.
func (r *Runner) recordDeviceRows(it *Item, conv Converted) {
	if conv.DeviceRows == 0 {
		return
	}
	if r.res.DeviceRows == nil {
		r.res.DeviceRows = &DeviceRowsResult{}
	}
	d := r.res.DeviceRows
	d.Pages = append(d.Pages, DeviceRowsPage{
		Title: capRunes(designText(it.Title), builderTitleRunes),
		Path:  capRunes(designText(pathOf(it.Link)), builderTitleRunes),
		Rows:  conv.DeviceRows,
	})
}

func deviceRowsSection(d *DeviceRowsResult) ReportSection {
	sec := ReportSection{
		Title:   "Device-only rows",
		Summary: plural(len(d.Pages), "page has", "pages have") + " " + deviceRowsReason,
	}
	for i, p := range d.Pages {
		if i == builderLinesMax {
			sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: fmt.Sprintf("and %d more", len(d.Pages)-builderLinesMax)})
			break
		}
		sec.Lines = append(sec.Lines, ReportLine{
			Status: LineNote,
			Label:  firstNonEmpty(p.Path, p.Title),
			Detail: plural(p.Rows, "row", "rows"),
		})
	}
	return sec
}
