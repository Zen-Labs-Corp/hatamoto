package wpimport

import (
	"bytes"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/designprofile"
)

func designFixtureResult() *Result {
	p := designprofile.Profile{
		Theme: "Astra", Header: "logo-left", FooterColumns: 3,
		Colors:      designprofile.Colors{Primary: "#1e6fd9", Accent: "#f59e0b", Text: "#1f2937"},
		BodyFont:    designprofile.Font{Family: "Proxima Nova", Provider: "adobe"},
		HeadingFont: designprofile.Font{Family: "Merriweather", Provider: "google"},
	}
	_, notes := designprofile.Map(p)
	return &Result{Design: &DesignResult{Profile: p, Source: "static", Logo: "imported", Icon: "kept", Notes: notes}}
}

func TestDesignSectionLines(t *testing.T) {
	sec := DesignSection(designFixtureResult())
	if sec == nil || sec.Title != "Design" || sec.Summary != "matched from Astra" {
		t.Fatalf("section %+v", sec)
	}
	got := map[string]ReportLine{}
	for _, l := range sec.Lines {
		got[l.Label] = l
	}
	for label, want := range map[string]string{
		"Logo and site icon": "logo copied",
		"Colours":            "primary #1e6fd9, accent #f59e0b, text #1f2937",
		"Fonts":              "Proxima Nova (body), Merriweather (headings)",
		"Header":             "logo left + menu right",
		"Footer":             "3 columns",
	} {
		l, ok := got[label]
		if !ok || l.Status != LineImported || !strings.Contains(l.Detail, want) {
			t.Errorf("%s: %+v", label, l)
		}
	}
	l := got["Fonts approximated"]
	if l.Status != LinePartly || !strings.Contains(l.Detail, "Proxima Nova") || !strings.Contains(l.Detail, "Montserrat") {
		t.Errorf("approximated line %+v", l)
	}
	var kept bool
	for _, l := range sec.Lines {
		kept = kept || (l.Status == LineNote && l.Detail == "kept the current site icon")
	}
	if !kept {
		t.Errorf("lines %+v", sec.Lines)
	}
}

func TestDesignSectionNil(t *testing.T) {
	if DesignSection(nil) != nil || DesignSection(&Result{}) != nil {
		t.Error("no design, no section")
	}
}

func TestDesignSectionStripsHostileValues(t *testing.T) {
	r := &Result{Design: &DesignResult{Profile: designprofile.Profile{
		Theme:       "Evil\x1b[31m<b>Theme</b>",
		Colors:      designprofile.Colors{Primary: "red;}</style>", Accent: "#ABCDEF"},
		BodyFont:    designprofile.Font{Family: "<script>alert(1)</script>Font\x00\x07" + strings.Repeat("x", 200)},
		HeadingFont: designprofile.Font{Family: "Fine"},
	}}}
	sec := DesignSection(r)
	var b bytes.Buffer
	WriteReportText(&b, r)
	all := sec.Summary + b.String()
	for _, l := range sec.Lines {
		all += l.Label + l.Detail
	}
	for _, bad := range []string{"<", ">", "\x1b", "\x00", "\x07", "red;}", "#ABCDEF"} {
		if strings.Contains(all, bad) {
			t.Errorf("output holds %q:\n%s", bad, all)
		}
	}
	for _, l := range sec.Lines {
		if l.Label == "Fonts" && len([]rune(l.Detail)) > 60+len(" (body), Fine (headings)") {
			t.Errorf("font name not capped: %q", l.Detail)
		}
	}
}

func TestWriteReportTextPrintsTheDesign(t *testing.T) {
	var b bytes.Buffer
	WriteReportText(&b, designFixtureResult())
	out := b.String()
	for _, want := range []string{"Design", "matched from Astra", "Colours", "Fonts approximated", "Partly"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "WordPress import report") {
		t.Errorf("the ACF headline belongs to ACF and forms runs:\n%s", out)
	}
}
