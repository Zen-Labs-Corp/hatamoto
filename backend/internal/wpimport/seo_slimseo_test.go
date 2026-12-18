package wpimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Slim SEO registers the REST namespace "slim-seo" and prints its values in
// each page's head, like the plugins read the same way. Without it, every
// page lost its title, description, canonical and noindex.
func TestLoadSEOReadsSlimSEO(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/thank-you/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><head><meta name='robots' content='max-image-preview:large, noindex, follow' />
<title>Thank You &#8211; Garden Care</title>
<meta name="description" content="Thanks, we will call you back.">
<link rel="canonical" href="https://other.example/thanks/"></head></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	d := &Dump{Site: Site{Title: "Garden Care"}, Items: []Item{{ID: "22", Type: "page", Status: wpPublish, Link: srv.URL + "/thank-you/"}}}
	d.Detect.Namespaces = []string{"wp/v2", "slim-seo", "slim-seo-redirection"}
	src.loadSEO(context.Background(), d)
	if d.Detect.SEOPlugin != "slimseo" {
		t.Fatalf("SEO plugin = %q, want slimseo", d.Detect.SEOPlugin)
	}
	s := d.Items[0].SEO
	if !s.NoIndex || s.Description != "Thanks, we will call you back." || s.Title != "Thank You \u2013 Garden Care" || s.Canonical != "https://other.example/thanks/" {
		t.Errorf("item SEO = %+v", s)
	}
	rep := Scan(d, srv.URL)
	for _, p := range rep.UnsupportedPlugins {
		if p == "slim-seo" {
			t.Errorf("slim-seo listed as unsupported: %v", rep.UnsupportedPlugins)
		}
	}
}
