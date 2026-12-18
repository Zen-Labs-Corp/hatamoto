package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// plainWP is a WordPress on plain permalinks: posts at /?p=N, pages at
// /?page_id=N, and its sitemap at /?sitemap=index (/wp-sitemap.xml is not
// routed without pretty permalinks). withSitemap false serves no sitemap at all.
func plainWP(t *testing.T, withSitemap bool) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if withSitemap && r.URL.Path == "/" && q.Get("sitemap") != "" {
			w.Header().Set("Content-Type", "application/xml")
			if q.Get("sitemap") == "index" {
				fmt.Fprintf(w, `<?xml version="1.0"?><sitemapindex><sitemap><loc>%s/?sitemap=posts&amp;sitemap-subtype=post&amp;paged=1</loc></sitemap></sitemapindex>`, srv.URL)
				return
			}
			fmt.Fprintf(w, `<?xml version="1.0"?><urlset><url><loc>%[1]s/?p=21</loc></url><url><loc>%[1]s/?page_id=14</loc></url><url><loc>%[1]s/?cat=3</loc></url></urlset>`, srv.URL)
			return
		}
		route := q.Get("rest_route")
		if route == "" {
			if !strings.HasPrefix(r.URL.Path, "/wp-json") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			route = strings.TrimPrefix(r.URL.Path, "/wp-json")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		switch route {
		case "/", "":
			fmt.Fprintf(w, `{"name":"Plain","url":%q,"home":%q,"namespaces":["wp/v2"]}`, srv.URL, srv.URL)
		case "/wp/v2/types":
			fmt.Fprint(w, `{"post":{"slug":"post","name":"Posts","rest_base":"posts"},"page":{"slug":"page","name":"Pages","rest_base":"pages"}}`)
		case "/wp/v2/posts":
			fmt.Fprintf(w, `[{"id":21,"slug":"replace-a-chain","status":"publish","link":"%s/?p=21","title":{"rendered":"Chains"},"content":{"rendered":"<p>x</p>"}}]`, srv.URL)
		case "/wp/v2/pages":
			fmt.Fprintf(w, `[{"id":14,"slug":"about-us","status":"publish","link":"%s/?page_id=14","title":{"rendered":"About"},"content":{"rendered":"<p>x</p>"}}]`, srv.URL)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func loadPlain(t *testing.T, srv *httptest.Server) *Dump {
	t.Helper()
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// On plain permalinks WordPress serves its sitemap at /?sitemap=index. The
// scan used to find none, so the URL audit checked "0 old addresses".
func TestRESTReadsThePlainPermalinkSitemap(t *testing.T) {
	srv := plainWP(t, true)
	d := loadPlain(t, srv)
	want := []string{srv.URL + "/?p=21", srv.URL + "/?page_id=14", srv.URL + "/?cat=3"}
	if strings.Join(d.OldURLs, " ") != strings.Join(want, " ") {
		t.Errorf("old URLs %q, want %q", d.OldURLs, want)
	}
}

// Without any sitemap the scan says "the URL audit uses the links of the
// imported items"; over REST it used none, so the audit checked nothing.
func TestRESTWithoutSitemapAuditsTheItemLinks(t *testing.T) {
	srv := plainWP(t, false)
	d := loadPlain(t, srv)
	if len(d.OldURLs) != 2 || !strings.Contains(strings.Join(d.OldURLs, " "), "/?p=21") || !strings.Contains(strings.Join(d.OldURLs, " "), "/?page_id=14") {
		t.Errorf("old URLs %q, want the links of the published post and page", d.OldURLs)
	}
}

// /?p=21 on the new site is the home page with the query ignored: it answers
// 200, but not with the old page, so the audit must not count it as passing.
func TestAuditQueryAddressShowingAnotherPageFails(t *testing.T) {
	home := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/about-us/" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	res := Audit(context.Background(), "http://old.test", []string{
		"http://old.test/?p=21", "http://old.test/?page_id=14", "http://old.test/?cat=3", "http://old.test/about-us/", "http://old.test/?utm_source=x",
	}, HandlerProber{Handler: home, Host: "old.test"})
	if res.OK != 2 || len(res.Failures) != 3 {
		t.Fatalf("ok %d, failures %+v; want 2 passing (/about-us/ and a tracking query) and the 3 WordPress query addresses failing", res.OK, res.Failures)
	}
	for _, f := range res.Failures {
		if !strings.Contains(f.Reason, "cannot be forwarded") {
			t.Errorf("%s: reason %q does not say why", f.URL, f.Reason)
		}
	}
}

// The scan of a plain-permalink site said every old address "gets a 301
// redirect"; none can be made, and it now says so.
func TestScanPlainPermalinksSaysTheyCannotBeForwarded(t *testing.T) {
	d := &Dump{Site: Site{URL: "http://old.test"}, Items: []Item{
		{ID: "21", Type: "post", Status: wpPublish, Slug: "chains", Link: "http://old.test/?p=21"},
		{ID: "14", Type: "page", Status: wpPublish, Slug: "about-us", Link: "http://old.test/?page_id=14"},
	}}
	r := Scan(d, "test")
	if !strings.Contains(strings.Join(r.Warnings, "\n"), "plain permalinks (?p=12)") {
		t.Errorf("warnings %q, want the plain permalinks line", r.Warnings)
	}
	pretty := &Dump{Site: Site{URL: "http://old.test", Permalink: "/%postname%/"}, Items: []Item{
		{ID: "21", Type: "post", Status: wpPublish, Slug: "chains", Link: "http://old.test/chains/"},
	}}
	if w := strings.Join(Scan(pretty, "test").Warnings, "\n"); strings.Contains(w, "plain permalinks") {
		t.Errorf("pretty permalinks warned: %q", w)
	}
}
