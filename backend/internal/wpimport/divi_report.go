package wpimport

import (
	"fmt"
	"strings"
)

// maxDiviReportPages caps the per-page lines of the report; the rest is counted.
const maxDiviReportPages = 200

// diviEditedNote is the note of a page left alone because it was edited in
// Hatamoto since the import.
const diviEditedNote = "edited in Hatamoto, layout not applied"

// DiviResult is what the Divi layout conversion did. It holds paths, shortcode
// names, counts and slugs only, never text of the source site.
type DiviResult struct {
	Pages []DiviPage `json:"pages,omitempty"`
	// More counts the pages beyond maxDiviReportPages, which have no line.
	More      int `json:"more,omitzero"`
	Layouts   int `json:"layouts,omitzero"`
	NeedsLook int `json:"needs_look,omitzero"`
	// Posts counts the items of types without a builder, flattened to clean HTML.
	Posts int `json:"posts,omitzero"`
}

// DiviPage is the report line of one page.
type DiviPage struct {
	Path    string   `json:"path"` // old-site path from Item.Link
	Mapped  int      `json:"mapped"`
	Dropped []string `json:"dropped,omitempty"` // shortcode names whose text was kept
	Forms   []string `json:"forms,omitempty"`   // imported form slugs
	Layout  bool     `json:"layout"`            // page_doc written
	Note    string   `json:"note,omitempty"`    // why the layout was not applied or kept
}

// edited reports whether the page was left alone as edited in Hatamoto.
func (p DiviPage) edited() bool { return p.Note == diviEditedNote }

// clean reports whether the page needs no look: layout kept, nothing dropped.
func (p DiviPage) clean() bool { return p.Layout && len(p.Dropped) == 0 && p.Note == "" }

// add records one page: a line while under the cap, else only the counts.
func (d *DiviResult) add(p DiviPage) {
	if p.Layout {
		d.Layouts++
	}
	if !p.clean() {
		d.NeedsLook++
	}
	if len(d.Pages) >= maxDiviReportPages {
		d.More++
		return
	}
	d.Pages = append(d.Pages, p)
}

// diviName keeps the shortcode-name characters of s, so the report never
// carries other source text.
func diviName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' {
			return r
		}
		return -1
	}, s)
}

func diviPageDetail(p DiviPage) string {
	if p.edited() {
		return p.Note
	}
	parts := []string{fmt.Sprintf("Divi: %d mapped, %d dropped", p.Mapped, len(p.Dropped))}
	for _, f := range p.Forms {
		parts = append(parts, fmt.Sprintf("contact form -> form %q", diviName(f)))
	}
	if len(p.Dropped) > 0 {
		names := make([]string, len(p.Dropped))
		for i, n := range p.Dropped {
			names[i] = diviName(n)
		}
		parts = append(parts, "dropped "+strings.Join(names, ", ")+" (text kept)")
	}
	if p.Note != "" {
		parts = append(parts, p.Note)
	}
	return strings.Join(parts, "; ")
}

func diviSection(d *DiviResult) ReportSection {
	sec := ReportSection{Title: "Page builders", Summary: fmt.Sprintf("Divi (%s)", plural(len(d.Pages)+d.More, "page", "pages"))}
	sec.Lines = append(sec.Lines, ReportLine{Status: LineMapped, Label: "Layouts kept",
		Detail: plural(d.Layouts, "page", "pages") + " opened as builder layouts"})
	if d.NeedsLook > 0 {
		sec.Lines = append(sec.Lines, ReportLine{Status: LinePartly, Label: "Needs a look", Detail: plural(d.NeedsLook, "page", "pages")})
	}
	for _, p := range d.Pages {
		status := LinePartly
		switch {
		case p.edited():
			status = LineSkipped
		case p.clean():
			status = LineMapped
		}
		sec.Lines = append(sec.Lines, ReportLine{Status: status, Label: p.Path, Detail: diviPageDetail(p)})
	}
	if d.More > 0 {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: plural(d.More, "more page", "more pages")})
	}
	if d.Posts > 0 {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote,
			Detail: fmt.Sprintf("Posts (no builder on type): %d, text kept as clean HTML", d.Posts)})
	}
	return sec
}
