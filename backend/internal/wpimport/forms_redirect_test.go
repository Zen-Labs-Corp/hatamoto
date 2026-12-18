package wpimport

import (
	"context"
	"strings"
	"testing"
)

// wpformsWithConfirmation is a WPForms form whose only confirmation is conf.
func wpformsWithConfirmation(t *testing.T, id, title, conf string) SourceForm {
	t.Helper()
	sf, err := wpformsFromJSON([]byte(`{"id":"`+id+`","fields":{"1":{"id":"1","type":"email","label":"Email","required":"1"}},
"settings":{"form_title":"`+title+`","submit_text":"Send","confirmations":{"1":`+conf+`}}}`), ViaREST)
	if err != nil {
		t.Fatal(err)
	}
	return sf
}

// A WPForms "Show Page" confirmation names the page by its WordPress id.
func TestWPFormsPageConfirmationKeepsThePageID(t *testing.T) {
	sf := wpformsWithConfirmation(t, "9", "Contact", `{"type":"page","message":"","page":"8","redirect":""}`)
	if sf.Mapped.RedirectPage != "8" || strings.Contains(strings.Join(sf.Mapped.Notes, ";"), "page confirmation not carried") {
		t.Errorf("redirect page = %q, notes = %v", sf.Mapped.RedirectPage, sf.Mapped.Notes)
	}
}

// After the move the thank-you page lives on this site: a confirmation that
// showed it, or redirected to its old address, must send visitors here and
// not back to the WordPress site. Other sites are left alone.
func TestFormRedirectsStayOnTheNewSite(t *testing.T) {
	r, repo := formTestRunner()
	r.hosts = map[string]bool{"old.example.test": true, "www.old.example.test": true}
	r.dump.Items = []Item{{ID: "8", Type: "page", Status: "publish", Title: "Thank You", Link: "https://old.example.test/thank-you/"}}
	r.dump.Forms = []SourceForm{
		wpformsWithConfirmation(t, "9", "Show page", `{"type":"page","page":"8"}`),
		wpformsWithConfirmation(t, "10", "Old address", `{"type":"redirect","redirect":"https://www.old.example.test/thank-you/?from=callback#top"}`),
		wpformsWithConfirmation(t, "11", "Other site", `{"type":"redirect","redirect":"https://booking.example.com/slots"}`),
		wpformsWithConfirmation(t, "12", "Missing page", `{"type":"page","page":"99"}`),
	}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range repo.byID {
		got[f.Name] = f.Settings.SuccessRedirectURL
	}
	want := map[string]string{
		"Show page":    "/thank-you/",
		"Old address":  "/thank-you/?from=callback#top",
		"Other site":   "https://booking.example.com/slots",
		"Missing page": "",
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s: redirect = %q, want %q", name, got[name], w)
		}
	}
	for _, line := range r.res.Forms.Forms {
		missing := strings.Contains(line.Note, "page confirmation not carried")
		if missing != (line.Title == "Missing page") {
			t.Errorf("%s: note = %q", line.Title, line.Note)
		}
	}
}
