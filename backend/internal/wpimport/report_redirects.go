package wpimport

import (
	"fmt"
	"sort"
	"strings"
)

// redirectSkipsMax caps the skipped rules listed; the rest is a count.
const redirectSkipsMax = 50

// redirectsSection is the Redirects block of the report. Sources come from an
// untrusted file; the text writer strips controls from every line.
func redirectsSection(rr *RedirectRulesResult) ReportSection {
	sec := ReportSection{
		Title: "Redirects",
		Summary: fmt.Sprintf("Added %d, updated %d, unchanged %d, skipped %d",
			rr.Added, rr.Updated, rr.Unchanged, len(rr.Skipped)),
	}
	if len(rr.ByOrigin) > 0 {
		origins := make([]string, 0, len(rr.ByOrigin))
		for o := range rr.ByOrigin {
			origins = append(origins, o)
		}
		sort.Strings(origins)
		parts := make([]string, 0, len(origins))
		for _, o := range origins {
			parts = append(parts, fmt.Sprintf("%s %d", o, rr.ByOrigin[o]))
		}
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: "From: " + strings.Join(parts, ", ")})
	}
	if n := len(rr.External); n > 0 {
		verb := "point"
		if n == 1 {
			verb = "points"
		}
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote,
			Detail: fmt.Sprintf("%s %s to other sites (external targets), listed below as \"external\".", plural(n, "redirect", "redirects"), verb)})
		for i, e := range rr.External {
			if i == redirectSkipsMax {
				sec.Lines = append(sec.Lines, ReportLine{Status: LineNote,
					Detail: fmt.Sprintf("and %d more external", n-redirectSkipsMax)})
				break
			}
			sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Label: e.Source, Detail: "external -> " + e.Target})
		}
	}
	if n := rr.OverLimit; n > 0 {
		verb := "were"
		if n == 1 {
			verb = "was"
		}
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote,
			Detail: fmt.Sprintf("%s over the %d limit %s not imported.", plural(n, "rule", "rules"), MaxRedirectRules, verb)})
	}
	shapes := make([]string, 0, len(rr.UnknownShape))
	for o, n := range rr.UnknownShape {
		if n > 0 {
			shapes = append(shapes, o)
		}
	}
	sort.Strings(shapes)
	for _, o := range shapes {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote,
			Detail: fmt.Sprintf("%s: %s of an unknown shape skipped.", o, plural(rr.UnknownShape[o], "rule", "rules"))})
	}
	for i, s := range rr.Skipped {
		if i == redirectSkipsMax {
			sec.Lines = append(sec.Lines, ReportLine{Status: LineNote,
				Detail: fmt.Sprintf("and %d more skipped", len(rr.Skipped)-redirectSkipsMax)})
			break
		}
		sec.Lines = append(sec.Lines, ReportLine{Status: LineSkipped, Label: s.Source, Detail: s.Reason})
	}
	if p := rr.Probe; p != nil {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: probeText(p)})
	}
	return sec
}

// keptDraftsSection lists the pages a redirect holds the URL of, apart from the
// skipped rules; nil when there are none.
func keptDraftsSection(rr *RedirectRulesResult) *ReportSection {
	if len(rr.KeptDrafts) == 0 {
		return nil
	}
	sec := &ReportSection{Title: "Pages kept as drafts (a redirect holds their URL)"}
	for _, d := range rr.KeptDrafts {
		sec.Lines = append(sec.Lines, ReportLine{
			Status:   LineDraft,
			Label:    d.Path,
			Detail:   "-> " + d.Target,
			EntityID: d.EntityID.String(),
		})
	}
	return sec
}

func probeText(p *ProbeResult) string {
	text := fmt.Sprintf("Old site check: %s checked, %s added", plural(p.Checked, "link", "links"), plural(p.Added, "redirect", "redirects"))
	for _, x := range []struct {
		n    int
		what string
	}{
		{p.Unreachable, "not reachable"},
		{p.NotFound, "not found"},
		{p.NotImported, "not imported"},
		{p.NotChecked, "not checked"},
	} {
		if x.n > 0 {
			text += fmt.Sprintf(", %d %s", x.n, x.what)
		}
	}
	return text
}
