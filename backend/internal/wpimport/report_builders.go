package wpimport

import (
	"fmt"
	"strings"
)

// Bounds of the page-builder report.
const (
	builderLinesMax   = 200 // page lines in the section; the rest is "and N more"
	builderNamesMax   = 6   // dropped widget names printed per page
	builderTitleRunes = 80  // longest page title or path printed
)

// BuilderResult is what the page-builder layouts of a run became.
type BuilderResult struct {
	Pages      []BuilderPage `json:"pages,omitempty"`
	PlainItems int           `json:"plain_items,omitzero"` // items of types without the builder: text kept as clean HTML
}

// BuilderPage is one page's layout outcome. It holds titles, paths and widget
// names only.
type BuilderPage struct {
	ID      string   `json:"id,omitempty"`
	Type    string   `json:"type,omitempty"`
	Title   string   `json:"title,omitempty"`
	Path    string   `json:"path,omitempty"`
	Builder string   `json:"builder,omitempty"`
	Route   string   `json:"route,omitempty"`
	Mapped  int      `json:"mapped,omitempty"`
	Dropped []string `json:"dropped,omitempty"`
	Layout  bool     `json:"layout,omitempty"` // a page_doc was written
	Note    string   `json:"note,omitempty"`
}

func (r *Runner) builderResult() *BuilderResult {
	if r.res.Builders == nil {
		r.res.Builders = &BuilderResult{}
	}
	return r.res.Builders
}

// recordBuilderPage adds one page to the report (pass 1 only).
func (r *Runner) recordBuilderPage(it *Item, res layoutResult) {
	p := BuilderPage{
		ID: it.ID, Type: it.Type, Title: designText(it.Title), Path: capRunes(designText(pathOf(it.Link)), builderTitleRunes),
		Builder: res.Builder, Route: res.Route, Mapped: res.Mapped, Layout: res.Doc != nil, Note: res.Note,
	}
	for _, d := range res.Dropped {
		if d = designText(d); d != "" {
			p.Dropped = append(p.Dropped, d)
		}
	}
	b := r.builderResult()
	b.Pages = append(b.Pages, p)
}

func builderSection(b *BuilderResult) ReportSection {
	sec := ReportSection{Title: "Page builders"}
	kept, look, html := 0, 0, false
	for _, p := range b.Pages {
		if p.Layout {
			kept++
		}
		if len(p.Dropped) > 0 || p.Note != "" {
			look++
		}
		html = html || p.Route == RouteHTML
	}
	if len(b.Pages) > 0 {
		sec.Summary = "Elementor (" + plural(len(b.Pages), "page", "pages") + ")"
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: fmt.Sprintf("Layouts kept: %s opened as builder layouts", plural(kept, "page", "pages"))})
		if look > 0 {
			sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: "Needs a look: " + plural(look, "page", "pages")})
		}
	}
	for i, p := range b.Pages {
		if i == builderLinesMax {
			sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: fmt.Sprintf("and %d more", len(b.Pages)-builderLinesMax)})
			break
		}
		sec.Lines = append(sec.Lines, builderPageLine(p))
	}
	if html {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: "* rebuilt from the finished page, because the site does not hand over its Elementor settings: spacing and columns can differ, so compare these pages with the old ones. An import from an export file has the exact settings"})
	}
	if b.PlainItems > 0 {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: fmt.Sprintf("Posts (no builder on type): %d, text kept as clean HTML", b.PlainItems)})
		if sec.Summary == "" {
			sec.Summary = "no builder layouts"
		}
	}
	return sec
}

func builderPageLine(p BuilderPage) ReportLine {
	label := firstNonEmpty(p.Path, capRunes(p.Title, builderTitleRunes))
	detail := firstNonEmpty(p.Builder, "Elementor")
	if p.Route == RouteHTML {
		detail += "*"
	}
	status := LineNote
	if p.Layout {
		status = LineMapped
		detail += fmt.Sprintf(" · %d mapped · %d dropped", p.Mapped, len(p.Dropped))
		if len(p.Dropped) > 0 {
			status = LinePartly
			names := p.Dropped
			more := ""
			if len(names) > builderNamesMax {
				more = fmt.Sprintf(" and %d more", len(names)-builderNamesMax)
				names = names[:builderNamesMax]
			}
			detail += ": " + strings.Join(names, ", ") + more + " (text kept)"
		}
	}
	if p.Note != "" {
		detail += " · " + p.Note
	}
	return ReportLine{Status: status, Label: label, Detail: detail}
}
