package wpimport

import (
	"bytes"
	"hatamoto.dev/core/internal/jsonx"
	"strings"
	"testing"
)

func TestMenuSection(t *testing.T) {
	res := &Result{MenuReport: &MenuResult{Menus: []MenuPlacement{
		{Name: "Main Menu", Location: "header", LayoutRemoved: []string{"Column", "Column", "Image"}},
		{Name: "Mobile main menu", Why: "mobile menu"},
		{Name: "Footer", Location: "footer"},
		{Name: "Spare"},
	}}}
	if len(ReportSections(res)) != 1 {
		t.Fatal("ReportSections ignores MenuReport")
	}
	var buf bytes.Buffer
	WriteReportText(&buf, res)
	out := buf.String()
	for _, want := range []string{
		"WordPress import report", "Menus", "4 menus, 2 with a location",
		"Main Menu: Header",
		"Mobile main menu: no location: mobile menu",
		"Spare: no location\n",
		"Main Menu: 3 mega-menu layout items removed (Column, Column, Image); their links moved up",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	if ReportSections(&Result{}) != nil {
		t.Error("empty result has sections")
	}
}

func TestMenuReportJSONCompatible(t *testing.T) {
	js, err := jsonx.Marshal(&Result{})
	if err != nil || strings.Contains(string(js), "menu_report") {
		t.Fatalf("empty result JSON %s (%v)", js, err)
	}
	var r Result
	if err := jsonx.Unmarshal([]byte(`{"created":1}`), &r); err != nil || r.MenuReport != nil {
		t.Fatalf("old result decodes to %+v (%v)", r, err)
	}
}
