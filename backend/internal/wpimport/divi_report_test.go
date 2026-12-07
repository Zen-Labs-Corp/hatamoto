package wpimport

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func diviReportFixture() *Result {
	d := &DiviResult{Posts: 31}
	d.add(DiviPage{Path: "/about", Mapped: 14, Layout: true})
	d.add(DiviPage{Path: "/contact", Mapped: 6, Layout: true, Forms: []string{"contact"}})
	d.add(DiviPage{Path: "/team", Mapped: 9, Layout: true, Dropped: []string{"et_pb_team_member"}})
	return &Result{Divi: d}
}

func TestDiviReportTextGolden(t *testing.T) {
	var b bytes.Buffer
	WriteReportText(&b, diviReportFixture())
	path := filepath.Join("testdata", "golden", "report-divi.txt")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(want) {
		t.Errorf("report text differs from %s (run with -update)\ngot:\n%s\nwant:\n%s", path, b.String(), want)
	}
}

func TestDiviReportSections(t *testing.T) {
	secs := ReportSections(diviReportFixture())
	if len(secs) != 1 || secs[0].Title != "Page builders" || secs[0].Summary != "Divi (3 pages)" {
		t.Fatalf("sections = %+v", secs)
	}
	if ReportSections(nil) != nil || ReportSections(&Result{}) != nil {
		t.Error("empty result has sections")
	}
	// Divi comes after ACF and forms.
	both := ReportSections(&Result{Forms: &FormsResult{}, Divi: &DiviResult{}})
	if len(both) != 2 || both[1].Title != "Page builders" {
		t.Errorf("sections = %+v", both)
	}
}

func TestDiviReportLines(t *testing.T) {
	d := &DiviResult{}
	d.add(DiviPage{Path: "/kept", Layout: true, Mapped: 1, Dropped: []string{"et_pb_x", "Bad Name\x1b"}, Note: "layout not kept (too many nodes), text kept"})
	d.add(DiviPage{Path: "/edited", Note: diviEditedNote})
	sec := diviSection(d)
	var got []string
	for _, l := range sec.Lines {
		got = append(got, string(l.Status)+"|"+l.Label+"|"+l.Detail)
	}
	want := []string{
		"mapped|Layouts kept|1 page opened as builder layouts",
		"partly|Needs a look|2 pages",
		"partly|/kept|Divi: 1 mapped, 2 dropped; dropped et_pb_x, adame (text kept); layout not kept (too many nodes), text kept",
		"skipped|/edited|" + diviEditedNote,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDiviReportCapsPages(t *testing.T) {
	d := &DiviResult{}
	for range maxDiviReportPages + 5 {
		d.add(DiviPage{Path: "/p", Layout: true})
	}
	sec := diviSection(d)
	if len(d.Pages) != maxDiviReportPages || d.More != 5 || d.Layouts != maxDiviReportPages+5 {
		t.Errorf("pages %d more %d layouts %d", len(d.Pages), d.More, d.Layouts)
	}
	if last := sec.Lines[len(sec.Lines)-1]; last.Status != LineNote || last.Detail != "5 more pages" {
		t.Errorf("last line = %+v", last)
	}
	if !strings.HasSuffix(sec.Summary, "(205 pages)") {
		t.Errorf("summary = %q", sec.Summary)
	}
}
