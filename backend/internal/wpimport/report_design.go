package wpimport

import (
	"regexp"
	"strings"
	"sync"
)

var designHexRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^#[0-9a-f]{6}$`) })

// designText makes a value of the old site safe to print: no control characters,
// no markup characters, at most 60 characters.
func designText(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>"&`, r) {
			return -1
		}
		return r
	}, stripControls(s))
	return capRunes(strings.TrimSpace(s), fontNameMax)
}

// DesignSection is the Design card of the report: what was taken over from the old
// site's look and what was approximated. Nil when the run found no design.
func DesignSection(r *Result) *ReportSection {
	if r == nil || r.Design == nil {
		return nil
	}
	d := r.Design
	sec := &ReportSection{Title: "Design", Summary: "matched from the old site"}
	if name := designText(d.Profile.Theme); name != "" {
		sec.Summary = "matched from " + name
	}

	var copied []string
	for _, img := range []struct{ what, status string }{{"logo", d.Logo}, {"site icon", d.Icon}} {
		switch img.status {
		case "imported":
			copied = append(copied, img.what)
		case "kept":
			sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: "kept the current " + img.what})
		}
	}
	if len(copied) > 0 {
		sec.Lines = append([]ReportLine{{Status: LineImported, Label: "Logo and site icon", Detail: strings.Join(copied, ", ") + " copied to the site settings"}}, sec.Lines...)
	}

	c := d.Profile.Colors
	var colours []string
	for _, x := range []struct{ name, hex string }{{"primary", c.Primary}, {"accent", c.Accent}, {"text", c.Text}, {"background", c.Background}} {
		if designHexRe().MatchString(x.hex) {
			colours = append(colours, x.name+" "+x.hex)
		}
	}
	if len(colours) > 0 {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineImported, Label: "Colours", Detail: strings.Join(colours, ", ")})
	}

	if r.Report != nil && r.Report.ThemeColours != "" {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Label: "Colours of blocks", Detail: r.Report.ThemeColours})
	}

	var fonts []string
	if f := designText(d.Profile.BodyFont.Family); f != "" {
		fonts = append(fonts, f+" (body)")
	}
	if f := designText(d.Profile.HeadingFont.Family); f != "" {
		fonts = append(fonts, f+" (headings)")
	}
	if len(fonts) > 0 {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineImported, Label: "Fonts", Detail: strings.Join(fonts, ", ")})
	}

	if h, ok := headerWords[d.Profile.Header]; ok {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineImported, Label: "Header", Detail: h})
	}
	if n := d.Profile.FooterColumns; n > 0 {
		sec.Lines = append(sec.Lines, ReportLine{Status: LineImported, Label: "Footer", Detail: plural(n, "column", "columns")})
	}

	for _, note := range d.Notes {
		note = designText(note)
		switch {
		case strings.Contains(note, "approximated as") && strings.Contains(note, "footer column"):
			sec.Lines = append(sec.Lines, ReportLine{Status: LinePartly, Label: "Footer approximated", Detail: note})
		case strings.Contains(note, "approximated as"):
			sec.Lines = append(sec.Lines, ReportLine{Status: LinePartly, Label: "Fonts approximated", Detail: note})
		case note != "":
			sec.Lines = append(sec.Lines, ReportLine{Status: LineNote, Detail: note})
		}
	}
	return sec
}

var headerWords = map[string]string{
	"logo-left":   "logo left + menu right",
	"centered":    "logo and menu centered",
	"topbar":      "top bar above the menu",
	"transparent": "transparent over the page",
}
