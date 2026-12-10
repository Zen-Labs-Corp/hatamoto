package wpimport

import (
	"fmt"
	"io"
	"strings"
	"unicode"
)

// LineStatus is how well one thing of the source was carried over.
type LineStatus string

// The statuses of a report line.
const (
	LineMapped   LineStatus = "mapped"
	LinePartly   LineStatus = "partly"
	LineImported LineStatus = "imported"
	LineSkipped  LineStatus = "skipped"
	LineNote     LineStatus = "note"
	// LineDraft is a page kept as a draft because a redirect holds its URL.
	LineDraft LineStatus = "draft"
	// LineReplaced is a source thing swapped for its imported counterpart,
	// such as form shortcodes in page bodies.
	LineReplaced LineStatus = "replaced"
)

// ReportLine is one line of the custom fields and forms report. It holds
// titles, slugs and counts only, never values of the source site.
type ReportLine struct {
	Status LineStatus
	Label  string
	Detail string
	// EntityID is the entity the admin links the line to (kept drafts); empty otherwise.
	EntityID string
}

// ReportSection is a titled group of report lines.
type ReportSection struct {
	Title   string
	Summary string
	Lines   []ReportLine
	Table   *ReportTable // set when the section reads best as a table (Menus)
}

// ReportTable is a small table of a report section: a caption, column names and rows.
type ReportTable struct {
	Caption string
	Columns []string
	Rows    []ReportRow
}

// ReportRow is one table row: the row heading and the other cells.
type ReportRow struct {
	Head  string
	Cells []ReportCell
}

// ReportCell is one table cell with the name of its column.
type ReportCell struct{ Label, Text string }

// reportTitleWidth is the width of the title column of the text report.
const reportTitleWidth = 44

// acfStructured reports whether a field type gets a line of its own.
func acfStructured(typ string) bool {
	switch typ {
	case "repeater", "group", "flexible_content", "relationship", "post_object", "page_link", "gallery":
		return true
	}
	return false
}

func acfTypeName(typ string) string { return strings.ReplaceAll(typ, "_", " ") }

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// ReportSections returns the ACF, forms and page builder sections of a
// result; nil when it has none, as for runs stored before they were imported.
func ReportSections(r *Result) []ReportSection {
	if r == nil || (r.ACF == nil && r.Forms == nil && r.Divi == nil && r.Builders == nil && r.MenuReport == nil && r.RedirectRules == nil && r.DeviceRows == nil) {
		return nil
	}
	var out []ReportSection
	if r.ACF != nil {
		out = append(out, acfSection(r.ACF))
	}
	if r.Forms != nil {
		out = append(out, formsSection(r.Forms))
	}
	if r.Divi != nil {
		out = append(out, diviSection(r.Divi))
	}
	if r.Builders != nil {
		out = append(out, builderSection(r.Builders))
	}
	if r.MenuReport != nil {
		out = append(out, menuSection(r.MenuReport))
	}
	if r.RedirectRules != nil {
		out = append(out, redirectsSection(r.RedirectRules))
		if d := keptDraftsSection(r.RedirectRules); d != nil {
			out = append(out, *d)
		}
	}
	if r.DeviceRows != nil {
		out = append(out, deviceRowsSection(r.DeviceRows))
	}
	return out
}

func acfSection(a *ACFResult) ReportSection {
	sec := ReportSection{Title: "Custom fields (ACF)", Summary: plural(a.Groups, "group", "groups") + " found"}
	if a.TypesGuessed {
		sec.Summary += ", types guessed"
	}
	type key struct{ group, target string }
	var order []key
	simple := map[key][]string{}
	var rest []ACFFieldResult
	for _, f := range a.Fields {
		label := firstNonEmpty(f.Label, "field")
		if f.Status == "mapped" && !acfStructured(f.Type) && f.Type != "location" {
			k := key{f.Group, f.Target}
			if _, ok := simple[k]; !ok {
				order = append(order, k)
			}
			simple[k] = append(simple[k], fmt.Sprintf("%s (%s)", label, acfTypeName(f.Type)))
			continue
		}
		rest = append(rest, f)
	}
	for _, k := range order {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineMapped, Label: k.group + " > " + strings.Join(simple[k], "  ")})
	}
	for _, f := range rest {
		sec.Lines = append(sec.Lines, acfFieldLine(f))
	}
	return sec
}

// acfFieldLine is the line of one field that is not a plain value.
func acfFieldLine(f ACFFieldResult) ReportLine {
	label := fmt.Sprintf("%s (%s)", firstNonEmpty(f.Label, "field"), acfTypeName(f.Type))
	switch {
	case f.Type == "location":
		return ReportLine{Status: LineSkipped, Label: f.Group, Detail: f.Note}
	case f.Status == "skipped":
		return ReportLine{Status: LineSkipped, Label: f.Group + " > " + label, Detail: f.Note}
	case f.Status == "partly" && strings.Contains(f.Note, "stored as text"):
		return ReportLine{Status: LinePartly, Label: label, Detail: "nested content kept as text, rebuild in the page editor"}
	case f.Status == "partly":
		return ReportLine{Status: LinePartly, Label: label, Detail: f.Note}
	}
	l := ReportLine{Status: LineMapped, Label: label, Detail: f.Note}
	switch f.Type {
	case "repeater":
		if f.Rows > 0 {
			l.Detail = plural(f.Rows, "row", "rows") + " rebuilt"
		}
	case "group":
		if f.Items > 0 {
			l.Detail = plural(f.Items, "item", "items") + " rebuilt"
		}
	case "flexible_content":
		if f.Items > 0 || f.Rows > 0 {
			l.Detail = fmt.Sprintf("%s, rows rebuilt with a \"layout\" key", plural(f.Items, "page", "pages"))
		}
	case "relationship", "post_object", "page_link":
		if f.Links > 0 {
			l.Detail = plural(f.Links, "link", "links") + ", second pass done"
		}
	case "gallery":
		l.Status, l.Detail = LinePartly, "kept as an image list; captions not carried"
	}
	return l
}

// viaLabel names how a form was read, for the report.
func viaLabel(via string) string {
	switch via {
	case ViaREST:
		return "REST"
	case ViaExport:
		return "export file"
	case ViaWXR:
		return "WordPress export"
	}
	return ""
}

// formLabel is "Title (Plugin, how it was read)" or, for a form rebuilt from a
// page, "Title (from the public page)". Runs stored before forms of other
// plugins were imported have no plugin and keep the bare title.
func formLabel(x FormResult) string {
	var tail string
	switch {
	case x.Via == ViaPage:
		tail = "from the public page"
	case x.Plugin != "" && viaLabel(x.Via) != "":
		tail = pluginName(x.Plugin) + ", " + viaLabel(x.Via)
	case x.Plugin != "":
		tail = pluginName(x.Plugin)
	default:
		return x.Title
	}
	return x.Title + " (" + tail + ")"
}

// notCarried words a dropped part of a form as "<x> not carried"; results
// stored by earlier versions already carry a suffix.
func notCarried(d string) string {
	if strings.HasSuffix(d, " not carried") {
		return d
	}
	return strings.TrimSuffix(d, " dropped") + " not carried"
}

// formDetail lists what came over for a form that was created.
func formDetail(x FormResult) string {
	var parts []string
	if x.Via != ViaPage {
		parts = append(parts, plural(x.Fields, "field", "fields"))
		switch x.Notify {
		case "":
		case "site admin":
			parts = append(parts, "notifications go to the site admin")
		default:
			parts = append(parts, "notifications go to the form's recipient")
		}
	}
	if x.Rules > 0 {
		parts = append(parts, plural(x.Rules, "conditional rule", "conditional rules"))
	}
	if x.Entries > 0 {
		parts = append(parts, plural(x.Entries, "entry", "entries"))
	}
	for _, d := range x.Dropped {
		parts = append(parts, notCarried(d))
	}
	if x.Note != "" {
		parts = append(parts, x.Note)
	}
	return strings.Join(parts, ", ")
}

func formsSection(f *FormsResult) ReportSection {
	sec := ReportSection{Title: "Forms", Summary: plural(f.Found, "form", "forms")}
	for _, x := range f.Forms {
		label := formLabel(x)
		switch x.Status {
		case "already":
			sec.Lines = append(sec.Lines, ReportLine{Status: LineImported, Label: label, Detail: "already imported"})
		case "skipped":
			sec.Lines = append(sec.Lines, ReportLine{Status: LineSkipped, Label: label, Detail: x.Note})
		case "partly":
			sec.Lines = append(sec.Lines, ReportLine{Status: LinePartly, Label: label, Detail: formDetail(x)})
		default:
			sec.Lines = append(sec.Lines, ReportLine{Status: LineImported, Label: label, Detail: formDetail(x)})
		}
	}
	for _, n := range f.Notes {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: n})
	}
	if f.ShortcodesReplaced > 0 {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineReplaced,
			Detail: fmt.Sprintf("%s in %s", plural(f.ShortcodesReplaced, "form shortcode", "form shortcodes"), plural(f.PagesWithShortcodes, "page", "pages"))})
	}
	if f.MailNotImported {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: "Notifications and mail templates are not imported: set the recipient under Forms."})
	}
	return sec
}

// Headline is the one-line outcome of a run for the report: what is new and
// what changed, so a re-run that did nothing says so.
func Headline(r *Result) string {
	n := r.Created
	changed := 0
	if r.ACF != nil {
		n += r.ACF.FieldsAdded
		changed = r.ACF.RelationsChanged
	}
	if r.Forms != nil {
		n += r.Forms.Created
	}
	if rr := r.RedirectRules; rr != nil {
		n += rr.Added
		changed += rr.Updated
	}
	prefix := "This run"
	if r.RunNumber > 0 {
		prefix = fmt.Sprintf("Run %d", r.RunNumber)
	}
	if n == 0 && changed == 0 {
		return prefix + ": nothing new, 0 changed"
	}
	return fmt.Sprintf("%s: %d new, %d changed", prefix, n, changed)
}

// WriteReportText writes the custom fields, forms and design report as plain
// text; nothing when the result has none of them.
func WriteReportText(w io.Writer, r *Result) {
	secs := ReportSections(r)
	if design := DesignSection(r); design != nil {
		secs = append(secs, *design)
	}
	if secs == nil {
		return
	}
	if r.ACF != nil || r.Forms != nil || r.Divi != nil || r.Builders != nil || r.MenuReport != nil || r.RedirectRules != nil {
		fmt.Fprintf(w, "  %-*s%s\n", reportTitleWidth-2, "WordPress import report", Headline(r))
	}
	for _, s := range secs {
		fmt.Fprintf(w, "  %-*s%s\n", reportTitleWidth-2, s.Title, s.Summary)
		for _, l := range s.Lines {
			fmt.Fprintln(w, reportLineText(l))
		}
	}
}

func stripControls(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// reportLineText renders one line with its status glyph and word.
func reportLineText(l ReportLine) string {
	// Titles come from the source site: no terminal escapes.
	l.Label, l.Detail = stripControls(l.Label), stripControls(l.Detail)
	text := l.Label
	if l.Label != "" && l.Detail != "" {
		text += ": " + l.Detail
	} else if l.Detail != "" {
		text = l.Detail
	}
	var glyph, word string
	switch l.Status {
	case LineMapped:
		glyph, word = "✔", "Mapped"
	case LineImported:
		glyph, word = "✔", "Imported"
	case LinePartly:
		glyph, word = "~", "Partly"
	case LineSkipped:
		glyph, word = "✗", "Skipped"
	case LineReplaced:
		glyph, word = "✔", "Replaced"
	case LineDraft:
		glyph, word = "~", "Draft"
	default:
		return "  " + text
	}
	return fmt.Sprintf("    %s %-12s%s", glyph, word, text)
}
