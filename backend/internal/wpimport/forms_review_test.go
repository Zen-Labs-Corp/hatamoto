package wpimport

import (
	"context"
	"strings"
	"testing"
)

// reviewReasons maps the titles on the pages-to-review list to their reasons.
func reviewReasons(rep *Report) map[string]string {
	out := map[string]string{}
	for _, n := range rep.LowFidelity {
		out[n.Title] = n.Reason
	}
	return out
}

// The scan runs before the owner adds the WPForms and Ninja Forms export
// files, so it says the forms are removed. After the run imported and placed
// the WPForms form, its page must no longer tell the owner to recreate it.
// The Ninja Forms export names another form than the page's shortcode: that
// form is imported but on no page, and the page and the form line say how to
// place it instead of asking for a second copy.
func TestReviewFormsAfterRun(t *testing.T) {
	r, _ := formTestRunner()
	r.opts.FormFiles = []string{"testdata/forms/wpforms-export.json", "testdata/forms/ninja-export-3.nff"}
	r.dump.Items = []Item{
		{ID: "15", Type: "page", Status: "publish", Title: "Contact Us", Content: `<p>Write to us.</p>[wpforms id="12"]`},
		{ID: "17", Type: "page", Status: "publish", Title: "Get a Quote", Content: `<p>Free quotes.</p>[ninja_form id=5]`},
		{ID: "18", Type: "page", Status: "publish", Title: "Ask a Gardener", Content: `<p>Ask us.</p>[formidable id=1]`},
	}
	r.res.Report = Scan(r.dump, "http://old.example.test")
	before := reviewReasons(r.res.Report)
	if !strings.Contains(before["Contact Us"], "form removed: WPForms") {
		t.Fatalf("scan reasons = %v, want the WPForms form called removed before the run", before)
	}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	after := reviewReasons(r.res.Report)
	if reason, listed := after["Contact Us"]; listed {
		t.Errorf("Contact Us still to review after its form was placed: %q", reason)
	}
	quote := after["Get a Quote"]
	if strings.Contains(quote, "recreate it") || !strings.Contains(quote, `form not placed: Ninja Forms form "Request a quote" was imported, put [form slug="request-a-quote"] here`) {
		t.Errorf("Get a Quote reason = %q, want it to place the imported form", quote)
	}
	if ask := after["Ask a Gardener"]; !strings.Contains(ask, "form removed: Formidable (recreate it with Hatamoto forms)") {
		t.Errorf("Ask a Gardener reason = %q, a form that was not imported still has to be recreated", ask)
	}
	if got := r.res.Report.FormsImported; got != 1 {
		t.Errorf("forms imported = %d, want 1 (the WPForms shortcode)", got)
	}
	if _, ok := r.res.Report.Shortcodes["wpforms"]; ok {
		t.Errorf("shortcodes removed = %v, the WPForms shortcode was replaced", r.res.Report.Shortcodes)
	}
	notes := map[string]string{}
	for _, f := range r.res.Forms.Forms {
		notes[f.Title] = f.Note
	}
	if n := notes["Request a quote"]; !strings.Contains(n, `not on any page: put [form slug="request-a-quote"] on the page it belongs to`) {
		t.Errorf("Ninja form note = %q, want the not-on-any-page note", n)
	}
	if n := notes["Signup"]; !strings.Contains(n, `not on any page: put [form slug="signup"]`) {
		t.Errorf("Signup note = %q, the export's second form is on no page either", n)
	}
	if n := notes["Contact form"]; strings.Contains(n, "not on any page") {
		t.Errorf("Contact form note = %q, but it is on Contact Us", n)
	}
	if pct := r.res.Report.Fidelity; pct.High != 1 || pct.Medium != 2 {
		t.Errorf("fidelity = %+v, want Contact Us counted as without loss", pct)
	}
}

// Without forms imported (forms switched off), the scan's reasons stay.
func TestReviewFormsWithoutFormsKeepsScan(t *testing.T) {
	r, _ := formTestRunner()
	r.dump.Items = []Item{{ID: "15", Type: "page", Status: "publish", Title: "Contact Us", Content: `[wpforms id="12"]`}}
	r.res.Report = Scan(r.dump, "http://old.example.test")
	want := reviewReasons(r.res.Report)["Contact Us"]
	r.reviewForms()
	if got := reviewReasons(r.res.Report)["Contact Us"]; got != want || !strings.Contains(got, "recreate it") {
		t.Errorf("reason = %q, want the scan's %q", got, want)
	}
}

// Elementor and Divi forms reach their pages through the builder layouts, not
// through a body shortcode: they are never called unplaced.
func TestReviewFormsLeavesBuilderFormsAlone(t *testing.T) {
	r, _ := formTestRunner()
	r.res.Report = Scan(r.dump, "http://old.example.test")
	r.res.Forms = &FormsResult{Forms: []FormResult{{Title: "Hero form", Slug: "hero-form", Status: "imported", Plugin: PluginElementor}}}
	r.reviewForms()
	if n := r.res.Forms.Forms[0].Note; n != "" {
		t.Errorf("note = %q, want none for an Elementor form", n)
	}
}
