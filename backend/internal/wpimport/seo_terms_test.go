package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"hatamoto.dev/core/internal/taxonomy"
)

// Only what the owner set on a category is kept, not what the template prints.
func TestLoadTermSEO(t *testing.T) {
	heads := map[string]string{
		"/":                  `<title>Example Cycles</title>`,
		"/category/news/":    `<title>News Archives - Example Cycles</title><meta name="description" content="Bikes sold and fixed">`,
		"/category/races/":   `<title>Races Archives - Example Cycles</title><meta name="description" content="Race reports.">`,
		"/category/repairs/": `<title>Repairs you can do at home - Example Cycles</title><meta name="description" content="Fixes with three tools.">`,
		"/category/staff/":   `<title>Staff Archives - Example Cycles</title><meta name="robots" content="noindex, follow">`,
		"/tag/steel/":        `<title>Steel Archives - Example Cycles</title>`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		fmt.Fprintf(w, "<html><head>%s</head></html>", heads[q.URL.Path])
	}))
	defer srv.Close()
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	term := func(tax, slug, name, desc string) Term {
		base := map[string]string{"category": "/category/", "post_tag": "/tag/"}[tax]
		return Term{Taxonomy: tax, Slug: slug, Name: name, Description: desc, Link: srv.URL + base + slug + "/"}
	}
	load := func() *Dump {
		d := &Dump{Site: Site{URL: srv.URL, Title: "Example Cycles", Tagline: "Bikes sold and fixed"}, Terms: []Term{
			term("category", "news", "News", ""), term("category", "races", "Races", "Race reports. All of them."),
			term("category", "repairs", "Repairs", ""), term("category", "staff", "Staff", ""), term("post_tag", "steel", "Steel", "")}}
		src.loadTermSEO(context.Background(), d, "yoast")
		return d
	}
	want := []*taxonomy.TermSEO{nil, nil, {MetaTitle: "Repairs you can do at home", MetaDescription: "Fixes with three tools."}, {NoIndex: true}, nil}
	for i, tm := range load().Terms {
		if (tm.SEO == nil) != (want[i] == nil) || tm.SEO != nil && *tm.SEO != *want[i] {
			t.Errorf("%s: %+v, want %+v", tm.Name, tm.SEO, want[i])
		}
	}

	// A coming soon page answers for every address.
	for p := range heads {
		if p != "/" {
			heads[p] = `<title>Back soon</title><meta name="robots" content="noindex">`
		}
	}
	for _, tm := range load().Terms[:4] {
		if tm.SEO != nil {
			t.Errorf("coming soon: %s got %+v", tm.Name, tm.SEO)
		}
	}
	// A site hidden as a whole.
	heads["/"] = `<title>Example Cycles</title><meta name="robots" content="noindex">`
	heads["/category/staff/"] = `<title>Staff only</title><meta name="robots" content="noindex">`
	for _, tm := range load().Terms {
		if tm.SEO != nil {
			t.Errorf("hidden site: %s got %+v", tm.Name, tm.SEO)
		}
	}
}

// The blog page decides about "noindex archives", a category does not.
func TestSampleURLsReadsThePostsPage(t *testing.T) {
	r := seoTestRunner(t, "http://127.0.0.1:1", Options{})
	r.dump.Terms = []Term{{Taxonomy: "category", Link: "http://127.0.0.1:1/category/staff/"}}
	if _, archive := r.sampleURLs(); archive != "" {
		t.Errorf("without a posts page: %q, want none", archive)
	}
	r.dump.Site.PostsPageID = 7
	r.dump.Items = []Item{{ID: "7", Type: "page", Status: wpPublish, Link: "http://127.0.0.1:1/news/"}}
	if _, archive := r.sampleURLs(); archive != "http://127.0.0.1:1/news/" {
		t.Errorf("archive = %q, want the posts page", archive)
	}
}
