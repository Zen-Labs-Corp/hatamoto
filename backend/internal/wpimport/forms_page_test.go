package wpimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

// pageRunner is a runner whose site is srv and whose items are items.
func pageRunner(t *testing.T, srvURL string, items ...Item) *Runner {
	t.Helper()
	u, err := url.Parse(srvURL)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := formTestRunner()
	r.opts.AllowPrivate = true
	r.siteHost = strings.ToLower(u.Hostname())
	r.dump = &Dump{Site: Site{URL: srvURL}, Items: items}
	return r
}

func TestPageFormsFetchesThePublicPageWithoutCredentials(t *testing.T) {
	page, err := os.ReadFile("testdata/forms/page-cf7.html")
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	var auth atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		hits.Add(1)
		auth.Store(req.Header.Get("Authorization"))
		_, _ = w.Write(page)
	}))
	defer srv.Close()
	r := pageRunner(t, srv.URL,
		Item{ID: "1", Content: `[contact-form-7 id="7"]`, Link: srv.URL + "/contact/"},
		Item{ID: "2", Content: `[contact-form-7 id="7"]`, Link: srv.URL + "/other/"})
	forms, notes := r.pageForms(context.Background(), map[string]bool{})
	if len(forms) != 1 || forms[0].Plugin != PluginCF7 || forms[0].ID != "7" || forms[0].Via != ViaPage || len(forms[0].Mapped.Fields) == 0 {
		t.Fatalf("forms = %+v", forms)
	}
	if len(notes) != 0 {
		t.Errorf("notes = %v", notes)
	}
	if hits.Load() != 1 {
		t.Errorf("fetches = %d, want 1 (the form was found on the first page)", hits.Load())
	}
	if a, _ := auth.Load().(string); a != "" {
		t.Errorf("Authorization header sent: %q", a)
	}
}

func TestPageFormsReadsARenderedBodyWithoutFetching(t *testing.T) {
	page, err := os.ReadFile("testdata/forms/page-wpforms.html")
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	r := pageRunner(t, srv.URL, Item{ID: "1", Content: string(page), Link: srv.URL + "/feedback/"})
	forms, _ := r.pageForms(context.Background(), map[string]bool{})
	if len(forms) != 1 || forms[0].Plugin != PluginWPForms || forms[0].ID != "12" {
		t.Fatalf("forms = %+v", forms)
	}
	if hits.Load() != 0 {
		t.Errorf("fetches = %d, want 0", hits.Load())
	}
}

func TestPageFormsSkipsKnownFormsAndForeignHosts(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	r := pageRunner(t, srv.URL,
		Item{ID: "1", Content: `[contact-form-7 id="7"]`, Link: srv.URL + "/a/"},
		Item{ID: "2", Content: `[gravityform id="3"]`, Link: "https://elsewhere.example.com/b/"})
	forms, _ := r.pageForms(context.Background(), map[string]bool{"cf7:7": true})
	if len(forms) != 0 || hits.Load() != 0 {
		t.Errorf("forms = %v, fetches = %d; want none", forms, hits.Load())
	}
}

func TestPageFormsCapsFetchesAndNotesFailures(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		http.Error(w, "gone", http.StatusNotFound)
	}))
	defer srv.Close()
	var items []Item
	for i := 0; i < maxFormPages+5; i++ {
		items = append(items, Item{ID: string(rune('a' + i)), Content: `[wpforms id="1"]`, Link: srv.URL + "/p" + string(rune('a'+i)) + "/"})
	}
	r := pageRunner(t, srv.URL, items...)
	forms, notes := r.pageForms(context.Background(), map[string]bool{})
	if len(forms) != 0 || len(notes) != 1 {
		t.Errorf("forms = %v, notes = %v", forms, notes)
	}
	if hits.Load() != maxFormPages {
		t.Errorf("fetches = %d, want %d", hits.Load(), maxFormPages)
	}
}

func TestFormsPageFormWithoutFieldsIsSkippedWithAdvice(t *testing.T) {
	r, repo := formTestRunner()
	r.dump = &Dump{Items: []Item{{ID: "1", Content: `<div class="nf-form-cont" id="nf-form-5-cont"></div>`}}}
	if err := r.importForms(context.Background()); err != nil {
		t.Fatal(err)
	}
	fr := r.res.Forms
	if fr == nil || len(fr.Forms) != 1 || fr.Forms[0].Status != "skipped" || !strings.Contains(fr.Forms[0].Note, "upload the export file") {
		t.Fatalf("forms result = %+v", fr)
	}
	if len(repo.byID) != 0 {
		t.Errorf("a form without fields was created")
	}
}

func TestPageFormsGetATitle(t *testing.T) {
	r := pageRunner(t, "http://example.test",
		Item{ID: "1", Title: "Contact us", Content: `<div class="gform_wrapper" id="gform_wrapper_3"><h3 class="gform_title">Quote request</h3><input name="input_1" type="text"></div>
<div class="wpforms-container" id="wpforms-12"><input name="wpforms[fields][1]" type="text"></div>`},
		Item{ID: "2", Content: `<div class="wpforms-container" id="wpforms-13"><input name="wpforms[fields][1]" type="text"></div>`})
	forms, _ := r.pageForms(context.Background(), map[string]bool{})
	got := map[string]string{}
	for _, f := range forms {
		got[f.ID] = f.Title
	}
	want := map[string]string{"3": "Quote request", "12": "Form on Contact us", "13": "WPForms form 13"}
	for id, title := range want {
		if got[id] != title {
			t.Errorf("form %s title = %q, want %q (all: %v)", id, got[id], title, got)
		}
	}
}

func TestSameSiteAcrossDefaultPorts(t *testing.T) {
	r := &Runner{siteHost: "example.com", hosts: map[string]bool{"example.com": true}, dump: &Dump{Site: Site{URL: "http://example.com"}}}
	for link, want := range map[string]bool{
		"https://example.com/x":      true,
		"http://example.com/x":       true,
		"https://example.com:8443/x": false,
	} {
		u, _ := url.Parse(link)
		if got := r.sameSite(u); got != want {
			t.Errorf("sameSite(%q) = %v, want %v", link, got, want)
		}
	}
}

func TestPageFetchableSameSiteHostAndPort(t *testing.T) {
	r := &Runner{siteHost: "example.com", hosts: map[string]bool{"example.com": true, "www.example.com": true}, dump: &Dump{Site: Site{URL: "https://example.com"}}}
	for link, want := range map[string]bool{
		"https://example.com/a/":      true,
		"https://www.example.com/a/":  true,
		"https://example.com:8443/a/": false,
		"https://example.com:6379/":   false,
		"https://other.test/a/":       false,
		"ftp://example.com/a/":        false,
	} {
		if got := r.pageFetchable(link); got != want {
			t.Errorf("pageFetchable(%q) = %v, want %v", link, got, want)
		}
	}
}
