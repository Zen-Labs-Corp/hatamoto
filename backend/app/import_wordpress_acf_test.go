package app

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/wpimport"
)

func acfCLIResult() *wpimport.Result {
	return &wpimport.Result{
		RunNumber: 2,
		ACF: &wpimport.ACFResult{Groups: 1, Fields: []wpimport.ACFFieldResult{
			{Group: "Listing", Label: "Price", Type: "number", Target: "listing", Status: "mapped"},
		}},
		Forms: &wpimport.FormsResult{Found: 1, Forms: []wpimport.FormResult{{Title: "Contact", Slug: "contact", Status: "imported", Fields: 3}}},
	}
}

func TestPrintImportResultACF(t *testing.T) {
	var b bytes.Buffer
	printImportResult(&b, acfCLIResult(), time.Second, false)
	for _, want := range []string{"Custom fields (ACF)", "Run 2: nothing new, 0 changed", "Forms  "} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, b.String())
		}
	}
	b.Reset()
	printImportResult(&b, &wpimport.Result{}, time.Second, false)
	if strings.Contains(b.String(), "Custom fields") || strings.Contains(b.String(), "WordPress import report") {
		t.Errorf("a result without ACF printed a section:\n%s", b.String())
	}
}

func TestPrintImportResultACFJSON(t *testing.T) {
	var b bytes.Buffer
	printImportResult(&b, acfCLIResult(), time.Second, true)
	for _, want := range []string{`"acf"`, `"forms"`} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("JSON lacks %s:\n%s", want, b.String())
		}
	}
}

// The pages to review are printed again after the run, as the run left them.
func TestPrintImportResultReview(t *testing.T) {
	var b bytes.Buffer
	res := &wpimport.Result{Report: &wpimport.Report{LowFidelity: []wpimport.ItemNote{{Type: "page", Title: "Get a Quote", Reason: "form not placed: Ninja Forms form \"Request a quote\" was imported, put [form slug=\"request-a-quote\"] here"}}}}
	printImportResult(&b, res, time.Second, false)
	if !strings.Contains(b.String(), "  Pages to review:\n    page \"Get a Quote\": form not placed: Ninja Forms form") {
		t.Errorf("output lacks the pages to review:\n%s", b.String())
	}
	b.Reset()
	printImportResult(&b, &wpimport.Result{Report: &wpimport.Report{}}, time.Second, false)
	if strings.Contains(b.String(), "Pages to review") {
		t.Errorf("a run without pages to review printed the heading:\n%s", b.String())
	}
}
