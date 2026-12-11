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
		"WordPress import report", "Menus", "4 menus imported, 2 placed in a theme location.",
		"Main Menu: Main navigation",
		"Mobile main menu: none: mobile menu",
		"Spare: none\n",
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

func TestMenuSectionClientView(t *testing.T) {
	sec := menuSection(&MenuResult{Menus: []MenuPlacement{
		{Name: "Main", Location: "header", From: "top-menu", Items: 12},
		{Name: "Footer", Location: "footer", From: "footer", Items: 6},
		{Name: "Mega", Items: 30, Mega: []string{"Max Mega Menu"}},
	}})
	if want := "3 menus imported, 2 placed in a theme location."; sec.Summary != want {
		t.Errorf("summary %q, want %q", sec.Summary, want)
	}
	want := [][3]string{
		{"Main", "12", "Main navigation (was top-menu)"},
		{"Footer", "6", "Footer"},
		{"Mega", "30", "none: mega-menu layout skipped (Max Mega Menu), links kept flat"},
	}
	if sec.Table == nil || len(sec.Table.Rows) != len(want) {
		t.Fatalf("table %+v", sec.Table)
	}
	if got := sec.Table.Columns; len(got) != 3 || got[0] != "Menu" || got[1] != "Items" || got[2] != "Location" {
		t.Errorf("columns %v", got)
	}
	for i, w := range want {
		r := sec.Table.Rows[i]
		if r.Head != w[0] || r.Cells[0].Text != w[1] || r.Cells[1].Text != w[2] || r.Cells[0].Label != "Items" || r.Cells[1].Label != "Location" {
			t.Errorf("row %d = %+v, want %v", i, r, w)
		}
	}
}

func TestMenuSectionHeldUnreadAndEmpty(t *testing.T) {
	sec := menuSection(&MenuResult{Menus: []MenuPlacement{
		{Name: "Footer", Location: "footer", Held: true, Items: 2},
		{Name: "Odd", MegaUnread: map[string]int{"UberMenu": 1, "Max Mega Menu": 3}},
		{Name: "Old", Location: "sidebar", From: "sidebar"},
	}})
	rows := sec.Table.Rows
	if got := rows[0].Cells[1].Text; got != "Footer (from an earlier import)" {
		t.Errorf("held cell %q", got)
	}
	want := "none: Max Mega Menu settings not recognised on 3 items, imported as plain links; UberMenu settings not recognised on 1 item, imported as plain links"
	if got := rows[1].Cells[1].Text; got != want {
		t.Errorf("unread cell %q", got)
	}
	if got := rows[1].Cells[0].Text; got != "--" {
		t.Errorf("zero items cell %q", got)
	}
	if got := locationLabel(""); got != "" {
		t.Errorf("empty label %q", got)
	}
}
