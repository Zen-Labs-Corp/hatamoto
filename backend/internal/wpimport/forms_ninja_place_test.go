package wpimport

import (
	"context"
	"os"
	"strings"
	"testing"
)

// ninjaRESTQuotePage is a page body as the REST API returns it in the edit
// context: Ninja Forms renders the form a second time in that request, so the
// wrapper id carries an instance suffix.
const ninjaRESTQuotePage = `<p class="wp-block-paragraph">Free written quotes for any garden job.</p>
<noscript class="ninja-forms-noscript-message">Notice: JavaScript is required for this content.</noscript>
<div id="nf-form-2_1-cont" class="nf-form-cont Array" aria-live="polite" role="form"><div class="nf-loading-spinner"></div></div>
<p>Or call us.</p>`

func TestWrapperFormRefNinjaInstanceSuffix(t *testing.T) {
	for id, want := range map[string]string{
		"nf-form-2_1-cont":  "ninja:2",
		"nf-form-12_3-cont": "ninja:12",
		"nf-form-2_-cont":   "",
		"nf-form-2_x-cont":  "",
		"nf-form-_1-cont":   "",
	} {
		r, ok := wrapperFormRef(id)
		if (want == "") == ok || (ok && r.Key() != want) {
			t.Errorf("%q = %v, %v; want %q", id, r, ok, want)
		}
	}
	refs := scanFormRefs(ninjaRESTQuotePage)
	if len(refs) != 1 || refs[0].Key() != "ninja:2" {
		t.Errorf("refs = %v, want [ninja:2]", refs)
	}
}

// Ninja Forms 3 exports have no form id: each field carries it as parent_id.
func TestNinjaExportIDFromParentID(t *testing.T) {
	f, err := os.Open("testdata/forms/ninja-export-3.nff")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	forms, err := ParseNinjaExport(f)
	if err != nil || len(forms) != 1 {
		t.Fatalf("forms = %v, err = %v", forms, err)
	}
	if sf := forms[0]; sf.ID != "2" || sf.NoID || sf.Title != "Request a quote" || len(sf.Mapped.Fields) != 4 {
		t.Errorf("source form = id %q noID %v title %q fields %d", sf.ID, sf.NoID, sf.Title, len(sf.Mapped.Fields))
	}
}

func TestNinjaExportParentIDMustAgree(t *testing.T) {
	for name, in := range map[string]string{
		"disagree":     `{"settings":{"title":"T"},"fields":[{"type":"textbox","key":"a","label":"A","parent_id":2},{"type":"textbox","key":"b","label":"B","parent_id":3}]}`,
		"not a number": `{"settings":{"title":"T"},"fields":[{"type":"textbox","key":"a","label":"A","parent_id":"2a"}]}`,
		"none":         `{"settings":{"title":"T"},"fields":[{"type":"textbox","key":"a","label":"A"}]}`,
	} {
		forms, err := ParseNinjaExport(strings.NewReader(in))
		if err != nil || len(forms) != 1 {
			t.Fatalf("%s: forms = %v, err = %v", name, forms, err)
		}
		if sf := forms[0]; !sf.NoID || !strings.HasPrefix(sf.ID, "x") {
			t.Errorf("%s: id %q noID %v, want a made-up id", name, sf.ID, sf.NoID)
		}
	}
}

// The owner uploads the Ninja Forms export on the options page of a REST
// import: the form is created and the page gets it where the old form was.
func TestNinjaExportPlacedOnRESTPage(t *testing.T) {
	r, repo := formTestRunner()
	r.opts.FormFiles = []string{"testdata/forms/ninja-export-3.nff"}
	r.dump.Items = []Item{{ID: "17", Type: "page", Status: "publish", Title: "Get a Quote", Content: ninjaRESTQuotePage}}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fr := r.res.Forms; fr == nil || fr.Created != 1 || len(r.res.Errors) != 0 || len(fr.Notes) != 0 {
		t.Fatalf("forms = %+v, errors = %v", fr, r.res.Errors)
	}
	if len(repo.byID) != 1 || r.formSlugs["ninja:2"] != "request-a-quote" {
		t.Fatalf("forms %d, slugs %v", len(repo.byID), r.formSlugs)
	}
	c := Convert(ninjaRESTQuotePage, false, WithForms(r.formSlugs))
	if !strings.Contains(c.HTML, `[form slug=&#34;request-a-quote&#34;]`) || strings.Contains(c.HTML, "nf-form") {
		t.Errorf("html = %q, want the form in place of the Ninja wrapper", c.HTML)
	}
	if c.FormsImported != 1 || len(c.Forms) != 0 {
		t.Errorf("imported = %d, removed = %v", c.FormsImported, c.Forms)
	}
	if !strings.Contains(c.HTML, "Free written quotes") || !strings.Contains(c.HTML, "Or call us.") {
		t.Errorf("page text lost: %q", c.HTML)
	}
}
