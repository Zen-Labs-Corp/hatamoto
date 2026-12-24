package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// slimSEOSite is a WordPress with Slim SEO and three posts whose public pages
// are answered by page.
func slimSEOSite(t *testing.T, page http.HandlerFunc) *Dump {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route, api := strings.CutPrefix(r.URL.Path, "/wp-json")
		if !api {
			page(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		switch route {
		case "/", "":
			fmt.Fprintf(w, `{"name":"Bakery","url":%q,"namespaces":["wp/v2","slim-seo"]}`, srv.URL)
		case "/wp/v2/types":
			fmt.Fprint(w, `{"post":{"slug":"post","name":"Posts","rest_base":"posts"}}`)
		case "/wp/v2/posts":
			var out []string
			for i, n := range []string{"Rye", "Spelt", "Oat"} {
				out = append(out, fmt.Sprintf(`{"id":%d,"slug":%q,"status":"publish","type":"post","link":"%s/%s/","title":{"rendered":%q},"content":{"rendered":"<p>x</p>"}}`,
					i+1, strings.ToLower(n), srv.URL, strings.ToLower(n), n))
			}
			fmt.Fprint(w, "["+strings.Join(out, ",")+"]")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Items) != 3 {
		t.Fatalf("%d items, want 3", len(d.Items))
	}
	return d
}

// A coming soon page is not the SEO data of every post behind it.
func TestSEOOfComingSoonPageIsLeftOut(t *testing.T) {
	d := slimSEOSite(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><head><title>Bakery is under construction</title><meta name="description" content="Back soon"><meta name="robots" content="noindex,nofollow"></head></html>`)
	})
	for _, it := range d.Items {
		if it.SEO.Title != "" || it.SEO.Description != "" || it.SEO.NoIndex || it.SEO.NoFollow {
			t.Errorf("%s took the SEO data of the coming soon page: %+v", it.Title, it.SEO)
		}
	}
	if w := strings.Join(d.Warnings, " "); !strings.Contains(w, `3 items were left out: their public pages all show "Bakery is under construction"`) {
		t.Errorf("warnings: %s", w)
	}
}

func TestSEOBehindMaintenanceModeNamesIt(t *testing.T) {
	d := slimSEOSite(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	if w := strings.Join(d.Warnings, " "); !strings.Contains(w, "3 items: the site answered 503, as a maintenance mode does") {
		t.Errorf("warnings: %s", w)
	}
}

func TestSEOOfOwnPagesIsKept(t *testing.T) {
	d := slimSEOSite(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><head><title>%s bread, baked daily</title><meta name="description" content="Bread"></head></html>`, strings.Trim(r.URL.Path, "/"))
	})
	for _, it := range d.Items {
		if want := it.Slug + " bread, baked daily"; it.SEO.Title != want {
			t.Errorf("title %q, want %q", it.SEO.Title, want)
		}
	}
}
