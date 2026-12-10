package wpimport

import (
	"bytes"
	"strings"
	"testing"
)

func TestDeviceRowsSection(t *testing.T) {
	res := &Result{DeviceRows: &DeviceRowsResult{Pages: []DeviceRowsPage{
		{Title: "Home", Path: "/", Rows: 1},
		{Title: "About", Path: "/about/", Rows: 2},
	}}}
	secs := ReportSections(res)
	if len(secs) != 1 {
		t.Fatalf("sections = %+v", secs)
	}
	s := secs[0]
	if s.Title != "Device-only rows" || s.Summary != "2 pages have rows shown on one device only (kept, hidden by device)" {
		t.Errorf("section = %+v", s)
	}
	if len(s.Lines) != 2 || s.Lines[1].Label != "/about/" || s.Lines[1].Detail != "2 rows" || s.Lines[0].Detail != "1 row" {
		t.Errorf("lines = %+v", s.Lines)
	}
	var buf bytes.Buffer
	WriteReportText(&buf, res)
	if out := buf.String(); !strings.Contains(out, "Device-only rows") || !strings.Contains(out, "/about/") {
		t.Errorf("text report:\n%s", out)
	}
	buf.Reset()
	WriteReportText(&buf, &Result{})
	if buf.Len() != 0 {
		t.Errorf("empty result printed %q", buf.String())
	}
}

func TestDeviceRowsSectionIsBounded(t *testing.T) {
	d := &DeviceRowsResult{}
	for range builderLinesMax + 5 {
		d.Pages = append(d.Pages, DeviceRowsPage{Title: "P", Rows: 1})
	}
	lines := deviceRowsSection(d).Lines
	if len(lines) != builderLinesMax+1 || lines[builderLinesMax].Detail != "and 5 more" {
		t.Errorf("%d lines, last %+v", len(lines), lines[len(lines)-1])
	}
}

func TestRecordDeviceRows(t *testing.T) {
	r := &Runner{res: &Result{}}
	it := &Item{Title: "Home\x1b[2J", Link: "https://example.test/home/"}
	r.recordDeviceRows(it, Converted{})
	if r.res.DeviceRows != nil {
		t.Fatal("a body without device rows was recorded")
	}
	r.recordDeviceRows(it, Converted{DeviceRows: 3})
	p := r.res.DeviceRows.Pages
	if len(p) != 1 || p[0].Rows != 3 || p[0].Path != "/home/" || strings.ContainsRune(p[0].Title, 0x1b) {
		t.Errorf("pages = %+v", p)
	}
}
