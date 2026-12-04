//go:build integration

package wpimport

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/form"
)

// emptyWXR is a WordPress export with no items: the environment needs a dump
// to start from, the tests replace it with one read over REST.
const emptyWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:content="http://purl.org/rss/1.0/modules/content/"
 xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>Form Site</title><link>https://old.example.test</link><description>Fixture</description><language>en-US</language>
<wp:base_site_url>https://old.example.test</wp:base_site_url></channel></rss>`

// newFormsEnv imports from the REST fixture site: forms are read with the
// application password, the page is added to the dump as the REST items
// reader would produce it. The id map and cleanup follow the site.
func newFormsEnv(t *testing.T, site *formsSite, pages ...Item) *acfEnv {
	t.Helper()
	e := newACFEnv(t, emptyWXR)
	e.dump = site.load(t, true)
	e.dump.Site.URL = site.srv.URL
	for i := range pages {
		pages[i].Type, pages[i].Status = "page", "publish"
		pages[i].Link = site.srv.URL + "/" + pages[i].Slug + "/"
		pages[i].Raw = pages[i].Content
	}
	e.dump.Items = append(e.dump.Items, pages...)
	e.host = strings.TrimPrefix(site.srv.URL, "http://")
	e.store = NewStore(e.db.Pool(), site.srv.URL)
	return e
}

// importedForms maps the slug of each form this source imported to the form.
func (e *acfEnv) importedForms() map[string]*form.Form {
	e.t.Helper()
	rows, err := e.db.Pool().Query(e.ctx, `SELECT target_id FROM hatamoto_import_map WHERE source = $1 AND kind = 'form'`, e.store.Ref())
	if err != nil {
		e.t.Fatal(err)
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			e.t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	out := map[string]*form.Form{}
	for _, id := range ids {
		f, err := e.d.Forms.GetForm(e.ctx, id)
		if err != nil {
			e.t.Fatal(err)
		}
		out[f.Slug] = f
	}
	return out
}

// body is the stored body of the imported page with the given source id.
func (e *acfEnv) body(wpID string) string {
	e.t.Helper()
	return strings.ReplaceAll(e.text(`SELECT coalesce(attributes->>'content', '') || coalesce(attributes->>'body', '') FROM hatamoto_entities WHERE metadata->>'import_key' = $1`, KeyPrefix(e.dump.Site.URL)+wpID), "&#34;", `"`)
}

func (e *acfEnv) submissions() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM hatamoto_form_submissions WHERE form_id IN (SELECT target_id FROM hatamoto_import_map WHERE source = $1 AND kind = 'form')`, e.store.Ref())
}

func cf7RESTRoutes(t *testing.T) map[string]string {
	return map[string]string{
		"/contact-form-7/v1/contact-forms":   formFixture(t, "cf7-rest-list.json"),
		"/contact-form-7/v1/contact-forms/7": formFixture(t, "cf7-rest-form.json"),
		"/contact-form-7/v1/contact-forms/9": `{"id": 9, "slug": "newsletter", "title": "Newsletter", "properties": {"form": "[email* your-email]"}}`,
		"/wp/v2/types":                       `{}`,
	}
}

func gfRESTRoutes(t *testing.T, routes map[string]string) map[string]string {
	routes["/gf/v2/forms"] = formFixture(t, "gf-rest-forms.json")
	routes["/gf/v2/forms/3"] = formFixture(t, "gf-rest-form.json")
	routes["/gf/v2/forms/3/entries"] = formFixture(t, "gf-rest-entries.json")
	return routes
}

// A1: a site read with an application password only gets its forms and the
// shortcodes and rendered wrappers of its pages are replaced.
func TestImportFormsOverREST_Integration(t *testing.T) {
	site := newFormsSite(t, `"wp/v2","contact-form-7/v1"`, cf7RESTRoutes(t))
	e := newFormsEnv(t, site, Item{ID: "50", Slug: "contact", Title: "Contact", Content: `<p>[contact-form-7 id="7" title="Contact"]</p>` +
		`<div class="wpcf7 no-js" id="wpcf7-f9-p50-o1"><form class="wpcf7-form"><input type="email" name="your-email"></form></div>`})

	r := e.run()
	fr := r.res.Forms
	if fr == nil || fr.Found != 2 || fr.Created != 2 {
		t.Fatalf("forms result = %+v", fr)
	}
	forms := e.importedForms()
	if len(forms) != 2 {
		t.Fatalf("imported forms = %d, want 2", len(forms))
	}
	body := e.body("50")
	if strings.Count(body, `[form slug="`) != 2 || strings.Contains(body, "contact-form-7") || strings.Contains(body, "wpcf7") {
		t.Errorf("body = %q, want both forms replaced", body)
	}
	if fr.ShortcodesReplaced != 2 || fr.PagesWithShortcodes != 1 {
		t.Errorf("replaced %d shortcodes in %d pages, want 2 in 1", fr.ShortcodesReplaced, fr.PagesWithShortcodes)
	}
	if !strings.Contains(reportText(r.res), "Replaced    2 form shortcodes in 1 page") {
		t.Errorf("report:\n%s", reportText(r.res))
	}
}

// A3: Gravity Forms are read over REST; entries are copied only when asked, with
// the time they were sent.
func TestImportGFEntriesOnlyWhenAsked_Integration(t *testing.T) {
	site := newFormsSite(t, `"wp/v2","gf/v2"`, gfRESTRoutes(t, map[string]string{"/wp/v2/types": `{}`}))
	e := newFormsEnv(t, site)

	r1 := e.run()
	if fr := r1.res.Forms; fr == nil || fr.Created != 1 || fr.EntriesCreated != 0 {
		t.Fatalf("run 1 forms = %+v", fr)
	}
	if n := e.submissions(); n != 0 {
		t.Fatalf("submissions with entries off = %d, want 0", n)
	}
	if site.calls["/gf/v2/forms/3/entries"] != 0 {
		t.Errorf("entries were fetched with the option off")
	}

	e.opts.FormEntries = true
	r2 := e.run()
	if fr := r2.res.Forms; fr == nil || fr.Created != 0 || fr.AlreadyImported != 1 || fr.EntriesCreated != 2 {
		t.Fatalf("run 2 forms = %+v", fr)
	}
	rows, err := e.db.Pool().Query(e.ctx, `SELECT created_at FROM hatamoto_form_submissions WHERE form_id IN (SELECT target_id FROM hatamoto_import_map WHERE source = $1 AND kind = 'form') ORDER BY created_at`, e.store.Ref())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []time.Time
	for rows.Next() {
		var ts time.Time
		if err := rows.Scan(&ts); err != nil {
			t.Fatal(err)
		}
		got = append(got, ts.UTC())
	}
	want := []time.Time{time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC), time.Date(2024, 2, 3, 4, 5, 6, 0, time.UTC)}
	if len(got) != 2 || !got[0].Equal(want[0]) || !got[1].Equal(want[1]) {
		t.Errorf("created_at = %v, want %v", got, want)
	}
}

// A5: a second run, with a REST source, an export file and entries on, creates
// no form and no entry.
func TestImportFormsSecondRunCreatesNothing_Integration(t *testing.T) {
	routes := gfRESTRoutes(t, cf7RESTRoutes(t))
	site := newFormsSite(t, `"wp/v2","contact-form-7/v1","gf/v2"`, routes)
	e := newFormsEnv(t, site)
	e.opts.FormEntries = true
	e.opts.FormFiles = []string{"testdata/forms/gf-export.json"}

	r1 := e.run()
	fr := r1.res.Forms
	if fr == nil || fr.Created < 4 || fr.EntriesCreated != 2 {
		t.Fatalf("run 1 forms = %+v", fr)
	}
	before, subs := e.counts(), e.submissions()
	r2 := e.run()
	if f := r2.res.Forms; f == nil || f.Created != 0 || f.EntriesCreated != 0 || f.AlreadyImported != fr.Created {
		t.Errorf("run 2 forms = %+v", f)
	}
	if after := e.counts(); after != before {
		t.Errorf("counts %+v -> %+v", before, after)
	}
	if got := e.submissions(); got != subs {
		t.Errorf("submissions %d -> %d", subs, got)
	}
}

// A form an older version imported is keyed by the bare Contact Form 7 id; the
// REST source finds it and imports nothing again.
func TestImportCF7LegacyKeyIsAlready_Integration(t *testing.T) {
	site := newFormsSite(t, `"wp/v2","contact-form-7/v1"`, cf7RESTRoutes(t))
	e := newFormsEnv(t, site)
	old, err := e.d.Forms.CreateForm(e.ctx, &form.CreateFormInput{Name: "Imported earlier", Slug: "imported-earlier", Status: form.StatusActive,
		Fields: []form.FormField{{ID: "f1", Type: "text", Label: "Name", Name: "name"}}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := e.store.StartRun(e.ctx, RunCompleted, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.Put(e.ctx, run.ID, KindForm, "7", old.ID, ""); err != nil {
		t.Fatal(err)
	}

	r := e.run()
	fr := r.res.Forms
	if fr == nil || fr.Found != 2 || fr.Created != 1 || fr.AlreadyImported != 1 {
		t.Fatalf("forms = %+v", fr)
	}
	for _, f := range fr.Forms {
		if f.Slug == "imported-earlier" && f.Status != "already" {
			t.Errorf("form 7 status = %q, want already", f.Status)
		}
	}
}
