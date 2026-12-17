package wpimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The SEO Framework registers no REST routes: the import finds it from the
// home page's comment and reads each published page's head.
func TestLoadSEOFindsTSFFromTheHomePage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><head><!-- The SEO Framework by Sybre Waaijer --><title>Home</title></head></html>`))
	})
	mux.HandleFunc("/thank-you/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><head><!-- The SEO Framework by Sybre Waaijer -->
<meta name="robots" content="noindex,max-snippet:-1">
<meta name="description" content="Thanks, we will call you.">
<title>Thank You • Garden Care</title></head></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	d := &Dump{Site: Site{Title: "Garden Care"}, Items: []Item{{ID: "22", Type: "page", Status: wpPublish, Link: srv.URL + "/thank-you/"}}}
	d.Detect.Namespaces = []string{"wp/v2", "oembed/1.0"}
	src.loadSEO(context.Background(), d)
	if d.Detect.SEOPlugin != "tsf" {
		t.Fatalf("SEO plugin = %q, want tsf", d.Detect.SEOPlugin)
	}
	s := d.Items[0].SEO
	if !s.NoIndex || s.Description != "Thanks, we will call you." || s.Title != "Thank You • Garden Care" {
		t.Errorf("item SEO = %+v", s)
	}
}
