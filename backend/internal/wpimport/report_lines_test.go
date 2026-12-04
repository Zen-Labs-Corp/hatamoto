package wpimport

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

var update = flag.Bool("update", false, "rewrite golden files")

func reportFixture() *Result {
	return &Result{
		RunNumber: 2,
		ACF: &ACFResult{Groups: 2, Fields: []ACFFieldResult{
			{Group: "Listing", Label: "Price", Type: "number", Target: "listing", Status: "mapped"},
			{Group: "Listing", Label: "Phone", Type: "text", Target: "listing", Status: "mapped"},
			{Group: "Listing", Label: "Photo", Type: "image", Target: "listing", Status: "mapped"},
			{Group: "Listing", Label: "Website", Type: "link", Target: "listing", Status: "mapped"},
			{Group: "Listing", Label: "Staff", Type: "repeater", Target: "listing", Status: "mapped", Rows: 41},
			{Group: "Listing", Label: "Related listings", Type: "relationship", Target: "listing", Status: "mapped", Links: 38},
			{Group: "Listing", Label: "Gallery", Type: "gallery", Target: "listing", Status: "mapped"},
			{Group: "Sections", Label: "Page sections", Type: "flexible_content", Target: "page", Status: "mapped", Items: 6, Rows: 14},
			{Group: "Sections", Label: "Nested blocks", Type: "flexible_content", Target: "page", Status: "partly",
				Note: "nested repeaters and flexible content inside rows are stored as text"},
			{Group: "Sections", Label: "Intro", Type: "text", Target: "page", Status: "partly",
				Note: "values kept as data, built-in types cannot gain fields"},
			{Group: "Sections", Label: "Map", Type: "google_map", Target: "page", Status: "skipped", Note: "a property map of another type exists; field skipped"},
		}},
		Forms: &FormsResult{Found: 5, ShortcodesReplaced: 7, PagesWithShortcodes: 6, Forms: []FormResult{
			{Title: "Contact", Slug: "contact", Status: "imported", Fields: 5, Plugin: PluginCF7, Via: ViaREST, Notify: NotifyRecipient},
			{Title: "Quote request", Slug: "quote-request", Status: "imported", Fields: 9, Plugin: PluginGF, Via: ViaREST, Notify: "site admin", Rules: 2, Entries: 31},
			{Title: "Job application", Slug: "job-application", Status: "partly", Fields: 6, Plugin: PluginWPForms, Via: ViaExport, Notify: "site admin",
				Dropped: []string{"payment field dropped"}},
			{Title: "Newsletter", Slug: "newsletter", Status: "partly", Fields: 2, Plugin: PluginCF7, Via: ViaPage, Notify: "site admin",
				Note: htmlPageNote},
			{Title: "Old form", Status: "already", Plugin: PluginNinja, Via: ViaExport},
		}, Notes: []string{"Entries are only copied from Gravity Forms; WPForms entries were not imported"}},
	}
}

func TestReportTextGolden(t *testing.T) {
	var b bytes.Buffer
	WriteReportText(&b, reportFixture())
	path := filepath.Join("testdata", "golden", "report-acf-cf7.txt")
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

func TestReportFormsFollowTheClientMockup(t *testing.T) {
	var b bytes.Buffer
	WriteReportText(&b, reportFixture())
	for _, want := range []string{
		"Forms                                     5 forms",
		"✔ Imported    Contact (Contact Form 7, REST): 5 fields, notifications go to the form's recipient",
		"✔ Imported    Quote request (Gravity Forms, REST): 9 fields, notifications go to the site admin, 2 conditional rules, 31 entries",
		"~ Partly      Job application (WPForms, export file): 6 fields, notifications go to the site admin, payment field not carried",
		"~ Partly      Newsletter (from the public page): fields rebuilt, notifications go to the site admin",
		"✔ Replaced    7 form shortcodes in 6 pages",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, b.String())
		}
	}
}

func TestReportFormsOldStoredResultKeepsItsWording(t *testing.T) {
	sec := formsSection(&FormsResult{Found: 1, MailNotImported: true, Forms: []FormResult{
		{Title: "Quote", Status: "partly", Fields: 4, Dropped: []string{"1 conditional rule not carried", "quiz dropped"}},
	}})
	if got := sec.Lines[0]; got.Label != "Quote" || got.Detail != "4 fields, 1 conditional rule not carried, quiz not carried" {
		t.Errorf("line = %+v", got)
	}
	if len(sec.Lines) != 2 || sec.Lines[1].Status != LineNote {
		t.Errorf("lines = %+v", sec.Lines)
	}
}

func TestReportTextNothingWithoutACFOrForms(t *testing.T) {
	var b bytes.Buffer
	WriteReportText(&b, &Result{RunNumber: 3, Created: 4})
	if b.Len() != 0 {
		t.Errorf("wrote %q", b.String())
	}
	if ReportSections(nil) != nil {
		t.Error("nil result has sections")
	}
}

func TestReportHeadline(t *testing.T) {
	r := &Result{RunNumber: 2, Created: 1, ACF: &ACFResult{FieldsAdded: 1, RelationsChanged: 1}, Forms: &FormsResult{Created: 1}}
	if got := Headline(r); got != "Run 2: 3 new, 1 changed" {
		t.Errorf("got %q", got)
	}
	if got := Headline(&Result{ACF: &ACFResult{}}); got != "This run: nothing new, 0 changed" {
		t.Errorf("got %q", got)
	}
}

func TestReportOldStoredResult(t *testing.T) {
	var r Result
	if err := jsonx.Unmarshal([]byte(`{"run_id":"00000000-0000-0000-0000-000000000000","created":3}`), &r, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	WriteReportText(&b, &r)
	if b.Len() != 0 || r.ACF != nil || r.Forms != nil {
		t.Errorf("old result gained a report: %q", b.String())
	}
}

func TestReportTextStripsControlCharacters(t *testing.T) {
	got := reportLineText(ReportLine{Status: LineMapped, Label: "Bad\x1b[2Jtitle\u009b", Detail: "x\ry"})
	if strings.ContainsAny(got, "\x1b\u009b\r") || !strings.Contains(got, "Bad[2Jtitle: xy") {
		t.Errorf("line = %q", got)
	}
}
