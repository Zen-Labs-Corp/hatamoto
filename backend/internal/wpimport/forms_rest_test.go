package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func formFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/forms/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// formsSite serves a WordPress REST API for the form sources. routes maps a
// REST route to its JSON body; an unlisted route answers 404. calls counts
// the requests per route.
type formsSite struct {
	srv    *httptest.Server
	mu     sync.Mutex
	calls  map[string]int
	status map[string]int
}

func newFormsSite(t *testing.T, namespaces string, routes map[string]string) *formsSite {
	t.Helper()
	fs := &formsSite{calls: map[string]int{}, status: map[string]int{}}
	fs.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := r.URL.Query().Get("rest_route")
		if route == "" {
			route = strings.TrimPrefix(r.URL.Path, "/wp-json")
		}
		fs.mu.Lock()
		fs.calls[route]++
		code := fs.status[route]
		fs.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		if code != 0 {
			w.WriteHeader(code)
			fmt.Fprint(w, `{"code":"rest_forbidden","message":"no"}`)
			return
		}
		switch route {
		case "/", "":
			fmt.Fprintf(w, `{"name":"Site","url":"http://x","namespaces":[%s]}`, namespaces)
		case "/wp/v2/settings":
			fmt.Fprint(w, `{}`)
		default:
			if body, ok := routes[route]; ok {
				fmt.Fprint(w, body)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(fs.srv.Close)
	return fs
}

func (fs *formsSite) load(t *testing.T, authed bool) *Dump {
	t.Helper()
	o := ClientOptions{URL: fs.srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}
	if authed {
		o.User, o.AppPassword = "admin", "abcd efgh"
	}
	src, err := NewRESTSource(RESTOptions{ClientOptions: o})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Load(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	return d
}

func formByKey(d *Dump, key string) *SourceForm {
	for i := range d.Forms {
		if formKey(d.Forms[i].Plugin, d.Forms[i].ID) == key {
			return &d.Forms[i]
		}
	}
	return nil
}

func TestRESTLoadsCF7Forms(t *testing.T) {
	site := newFormsSite(t, `"wp/v2","contact-form-7/v1"`, map[string]string{
		"/contact-form-7/v1/contact-forms":   formFixture(t, "cf7-rest-list.json"),
		"/contact-form-7/v1/contact-forms/7": formFixture(t, "cf7-rest-form.json"),
		"/contact-form-7/v1/contact-forms/9": `{"id": 9, "slug": "newsletter", "title": "Newsletter", "properties": {"form": "[email* your-email]"}}`,
		"/wp/v2/types":                       `{}`,
	})
	d := site.load(t, true)
	c := formByKey(d, "cf7:7")
	if c == nil || c.Via != ViaREST || len(c.Mapped.Fields) != 3 || c.Hash != "a1b2c3d" || c.Slug != "contact" {
		t.Fatalf("cf7:7 = %+v", c)
	}
	if !strings.HasPrefix(c.Mapped.Settings.NotifySubject, "New message from {{your_name}}") || c.Mapped.Settings.NotifyReplyTo != "your_email" {
		t.Errorf("subject = %q reply-to = %q", c.Mapped.Settings.NotifySubject, c.Mapped.Settings.NotifyReplyTo)
	}
	if n := formByKey(d, "cf7:9"); n == nil || len(n.Mapped.Fields) == 0 {
		t.Errorf("cf7:9 = %+v", n)
	}
	if len(d.Forms) != 2 || len(d.FormNeedsExport) != 0 {
		t.Errorf("forms=%d needs=%v warnings=%v", len(d.Forms), d.FormNeedsExport, d.Warnings)
	}
}

func TestRESTLoadsGFFormsWithoutEntries(t *testing.T) {
	site := newFormsSite(t, `"wp/v2","gf/v2"`, map[string]string{
		"/gf/v2/forms":           formFixture(t, "gf-rest-forms.json"),
		"/gf/v2/forms/3":         formFixture(t, "gf-rest-form.json"),
		"/gf/v2/forms/3/entries": formFixture(t, "gf-rest-entries.json"),
		"/wp/v2/types":           `{}`,
	})
	d := site.load(t, true)
	gf := formByKey(d, "gf:3")
	if gf == nil || gf.Via != ViaREST || gf.EntryCount != 3 || len(gf.Mapped.Fields) < 4 || gf.LoadEntries == nil {
		t.Fatalf("gf:3 = %+v", gf)
	}
	if site.calls["/gf/v2/forms/3/entries"] != 0 {
		t.Fatal("entries were fetched at load time")
	}
	b, err := jsonx.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "Ada Lovelace") {
		t.Error("Dump JSON holds entry data")
	}

	entries, err := gf.LoadEntries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 || entries[0].SourceID != "101" || entries[0].CreatedAt.Year() != 2024 || entries[0].Data["1"] != "Ada Lovelace" {
		t.Errorf("entries = %+v", entries)
	}
	if entries[2].Status != "trash" || len(entries[0].Data) != 3 {
		t.Errorf("entry data = %+v / %+v", entries[2], entries[0].Data)
	}
}

func TestRESTGFRefusedNeedsExport(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		site := newFormsSite(t, `"wp/v2","gf/v2"`, map[string]string{"/wp/v2/types": `{}`})
		site.status["/gf/v2/forms"] = code
		d := site.load(t, true)
		if len(d.Forms) != 0 || len(d.FormNeedsExport) != 1 || d.FormNeedsExport[0] != PluginGF {
			t.Errorf("%d: forms=%d needs=%v", code, len(d.Forms), d.FormNeedsExport)
		}
		found := false
		for _, w := range d.Warnings {
			found = found || strings.Contains(w, "Gravity Forms")
		}
		if !found {
			t.Errorf("%d: warnings = %v", code, d.Warnings)
		}
	}
}

func TestRESTLoadsWPFormsPosts(t *testing.T) {
	site := newFormsSite(t, `"wp/v2"`, map[string]string{
		"/wp/v2/posts":   `[]`,
		"/wp/v2/types":   `{"wpforms":{"rest_base":"wpforms"},"post":{"rest_base":"posts"}}`,
		"/wp/v2/wpforms": `[{"id": 55, "title": {"raw": "Contact form"}, "content": {"raw": "{\"id\":\"55\",\"fields\":{\"1\":{\"id\":\"1\",\"type\":\"text\",\"label\":\"Name\"}},\"settings\":{\"form_title\":\"Contact form\"}}"}}]`,
	})
	d := site.load(t, true)
	f := formByKey(d, "wpforms:55")
	if f == nil || f.Via != ViaREST || f.Title != "Contact form" || len(f.Mapped.Fields) != 1 {
		t.Fatalf("wpforms:55 = %+v (warnings %v)", f, d.Warnings)
	}
	for _, it := range d.Items {
		if it.Type == "wpforms" {
			t.Errorf("wpforms post became a content item: %+v", it)
		}
	}
}

func TestRESTWithoutApplicationPasswordReadsNoForms(t *testing.T) {
	site := newFormsSite(t, `"wp/v2","contact-form-7/v1","gf/v2"`, map[string]string{
		"/contact-form-7/v1/contact-forms": formFixture(t, "cf7-rest-list.json"),
		"/gf/v2/forms":                     formFixture(t, "gf-rest-forms.json"),
		"/wp/v2/types":                     `{}`,
	})
	d := site.load(t, false)
	if len(d.Forms) != 0 || site.calls["/contact-form-7/v1/contact-forms"] != 0 || site.calls["/gf/v2/forms"] != 0 {
		t.Errorf("forms=%d calls=%v", len(d.Forms), site.calls)
	}
}
