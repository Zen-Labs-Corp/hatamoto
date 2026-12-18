package wpimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// ninjaEntriesServer answers the Ninja Forms submissions route with the
// answer WordPress 7.2 and Ninja Forms 3.16.3 gave for the two entries of
// form 2, and counts the requests.
func ninjaEntriesServer(t *testing.T, calls *[]string) *httptest.Server {
	t.Helper()
	body, err := os.ReadFile("testdata/forms/ninja-rest-submissions.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		*calls = append(*calls, req.URL.Path+"?"+req.URL.RawQuery)
		if req.URL.Path != "/wp-json"+ninjaEntriesRoute || req.URL.Query().Get("form_ids") != "2" || req.URL.Query().Get("type") != "data" {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The owner adds the Ninja Forms export and ticks "Also import past entries"
// on an import from the site's address: the entries people sent through the
// quote form come across with their answers and the time they were sent.
func TestNinjaEntriesCopiedOverREST(t *testing.T) {
	var calls []string
	srv := ninjaEntriesServer(t, &calls)
	c, err := NewClient(ClientOptions{URL: srv.URL, User: "owner", AppPassword: "xxxx xxxx", AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep})
	if err != nil {
		t.Fatal(err)
	}
	r, repo := formTestRunner()
	r.opts.Client, r.opts.FormEntries = c, true
	// The export Ninja Forms 3.16.3 wrote for this quote form.
	r.opts.FormFiles = []string{"testdata/forms/ninja-export-quote.nff"}
	r.dump.Site.Timezone = "Australia/Melbourne"
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	fr := r.res.Forms
	if fr == nil || fr.Created != 1 || fr.EntriesCreated != 2 || fr.Forms[0].Entries != 2 {
		t.Fatalf("forms = %+v, calls = %v", fr, calls)
	}
	for _, n := range fr.Notes {
		if strings.Contains(n, "Ninja Forms entries") {
			t.Errorf("note %q, but the entries were copied", n)
		}
	}
	if len(repo.subs) != 2 {
		t.Fatalf("submissions = %d", len(repo.subs))
	}
	first := repo.subs[0]
	if want := time.Date(2026, 12, 17, 4, 5, 24, 0, time.UTC); !first.CreatedAt.Equal(want) {
		t.Errorf("first entry time = %v, want %v (15:05:24 in Melbourne)", first.CreatedAt, want)
	}
	if first.Data["your_name"] != "Alex Rowan" || first.Data["email"] != "alex.rowan@example.test" || first.Data["service"] != "hedge-trimming" {
		t.Errorf("first entry = %v", first.Data)
	}
	if extras, _ := first.Data["extras"].([]any); !slices.Equal(extras, []any{"green-waste", "mulching"}) {
		t.Errorf("checkbox answers = %v", first.Data["extras"])
	}
	if _, ok := repo.subs[1].Data["phone"]; ok {
		t.Errorf("an empty answer was copied: %v", repo.subs[1].Data)
	}
	if _, ok := first.Data["submit"]; ok {
		t.Errorf("the submit button became an answer: %v", first.Data)
	}
	// A second run copies nothing twice.
	r.res = &Result{}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(repo.subs) != 2 {
		t.Errorf("re-run copied again: %d submissions", len(repo.subs))
	}
}

// Without the application password (or from a WXR file) the entries cannot
// be read, and the report says what would bring them.
func TestNinjaEntriesNeedTheApplicationPassword(t *testing.T) {
	r, repo := formTestRunner()
	r.opts.FormEntries = true
	r.opts.FormFiles = []string{"testdata/forms/ninja-export-3.nff"}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(repo.subs) != 0 || !slices.Contains(r.res.Forms.Notes, "Ninja Forms entries are only copied when the import reads the site's address with an application password and the form's export file is added") {
		t.Errorf("subs %d, notes %q", len(repo.subs), r.res.Forms.Notes)
	}
}

// Entries of forms the import does not convert stay behind: the owner who
// asked for past entries is told so, even when no other form was found.
func TestEntriesOfFormsNotImportedAreReported(t *testing.T) {
	r, _ := formTestRunner()
	r.opts.FormEntries = true
	r.res.Report = &Report{Forms: []string{"Fluent Forms", "Formidable", "WPForms"}}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := "Past entries of Fluent Forms and Formidable forms were not copied: these forms are not imported. Keep a copy of the entries from WordPress before you switch"
	if r.res.Forms == nil || !slices.Contains(r.res.Forms.Notes, want) {
		t.Fatalf("forms = %+v, want the note %q", r.res.Forms, want)
	}
	r2, _ := formTestRunner()
	r2.res.Report = &Report{Forms: []string{"Fluent Forms"}}
	if err := r2.importForms(context.Background()); err != nil || r2.res.Forms != nil {
		t.Errorf("entries not asked for: forms = %+v, err = %v", r2.res.Forms, err)
	}
}
