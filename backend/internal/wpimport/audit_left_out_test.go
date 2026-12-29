package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSitemapPostType(t *testing.T) {
	for loc, want := range map[string]string{
		"http://x.test/wp-sitemap-posts-metform-form-1.xml":                          "metform-form",
		"http://x.test/wp-sitemap-posts-page-2.xml":                                  "page",
		"http://x.test/?sitemap=posts&sitemap-subtype=everest_form&paged=1":          "everest_form",
		"http://x.test/metform-form-sitemap.xml":                                     "metform-form",
		"http://x.test/forminator_forms-sitemap2.xml":                                "forminator_forms",
		"http://x.test/sitemap-post-type-mc4wp-form.xml":                             "mc4wp-form",
		"http://x.test/wp-sitemap-taxonomies-category-1.xml":                         "",
		"http://x.test/sitemap_index.xml":                                            "",
		"http://x.test/wp-sitemap-users-1.xml":                                       "",
		"http://x.test/?sitemap=taxonomies&sitemap-subtype=category&paged=1":         "",
		"http://x.test/sub/WP-SITEMAP-POSTS-METFORM-FORM-1.XML":                      "metform-form",
		"http://x.test/wp-sitemap-posts-metform-form-1.xml?ver=2&other=metform-form": "metform-form",
	} {
		if got := sitemapPostType(loc); got != want {
			t.Errorf("sitemapPostType(%q) = %q, want %q", loc, got, want)
		}
	}
}

// formSitemapWP is a WordPress whose core sitemap lists its pages and a MetForm
// form: MetForm keeps its forms in a public post type of its own.
func formSitemapWP(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wp-sitemap.xml":
			fmt.Fprintf(w, `<?xml version="1.0"?><sitemapindex><sitemap><loc>%[1]s/wp-sitemap-posts-page-1.xml</loc></sitemap><sitemap><loc>%[1]s/wp-sitemap-posts-metform-form-1.xml</loc></sitemap></sitemapindex>`, srv.URL)
			return
		case "/wp-sitemap-posts-page-1.xml":
			fmt.Fprintf(w, `<?xml version="1.0"?><urlset><url><loc>%s/tree-pruning/</loc></url></urlset>`, srv.URL)
			return
		case "/wp-sitemap-posts-metform-form-1.xml":
			fmt.Fprintf(w, `<?xml version="1.0"?><urlset><url><loc>%s/metform-form/tree-pruning-enquiry/</loc></url></urlset>`, srv.URL)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		switch strings.TrimPrefix(r.URL.Path, "/wp-json") {
		case "/", "":
			fmt.Fprintf(w, `{"name":"Forms","url":%q,"home":%q,"namespaces":["wp/v2"]}`, srv.URL, srv.URL)
		case "/wp/v2/types":
			fmt.Fprint(w, `{"page":{"slug":"page","name":"Pages","rest_base":"pages"}}`)
		case "/wp/v2/pages":
			fmt.Fprintf(w, `[{"id":14,"slug":"tree-pruning","status":"publish","link":"%s/tree-pruning/","title":{"rendered":"Tree Pruning"},"content":{"rendered":"<p>x</p>"}}]`, srv.URL)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The old sitemap lists a MetForm form, which the import leaves out on
// purpose. The scan keeps it among the old URLs, so the audit still asks for
// it, and marks it as left out.
func TestRESTSitemapMarksFormPluginAddresses(t *testing.T) {
	srv := formSitemapWP(t)
	d := loadPlain(t, srv)
	form := srv.URL + "/metform-form/tree-pruning-enquiry/"
	if len(d.OldURLs) != 2 {
		t.Fatalf("old URLs %q, want the page and the form", d.OldURLs)
	}
	if len(d.LeftOutURLs) != 1 || d.LeftOutURLs["/metform-form/tree-pruning-enquiry"] != "MetForm form" {
		t.Errorf("left out = %q, want only %s as a MetForm form", d.LeftOutURLs, form)
	}
	// The new site serves the page; the form record is not there.
	site := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tree-pruning/" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	res := Audit(context.Background(), d.Site.URL, d.OldURLs, HandlerProber{Handler: site})
	res.leaveOut(d.LeftOutURLs)
	if len(res.Failures) != 0 {
		t.Errorf("failures = %+v, want none: the form record is left out on purpose", res.Failures)
	}
	if len(res.LeftOut) != 1 || res.LeftOut[0].URL != "/metform-form/tree-pruning-enquiry/" {
		t.Errorf("left out = %+v", res.LeftOut)
	}
}

// The audit reports a left-out address that answers 404 apart from the
// failures; anything else about it stays a failure.
func TestAuditLeavesOutFormPluginAddresses(t *testing.T) {
	site := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tree-pruning/":
			w.WriteHeader(http.StatusOK)
		case "/metform-form/broken/":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	old := []string{"http://old.test/tree-pruning/", "http://old.test/metform-form/tree-pruning-enquiry/",
		"http://old.test/metform-form/broken/", "http://old.test/gone/"}
	res := Audit(context.Background(), "http://old.test", old, HandlerProber{Handler: site, Host: "old.test"})
	res.leaveOut(map[string]string{
		"/metform-form/tree-pruning-enquiry": "MetForm form",
		"/metform-form/broken":               "MetForm form",
	})
	if res.Checked != 4 || res.OK != 1 {
		t.Fatalf("checked %d ok %d, want 4 and 1", res.Checked, res.OK)
	}
	if len(res.LeftOut) != 1 || res.LeftOut[0].URL != "/metform-form/tree-pruning-enquiry/" || !strings.HasPrefix(res.LeftOut[0].Reason, "MetForm form, not a page") {
		t.Errorf("left out = %+v", res.LeftOut)
	}
	if len(res.Failures) != 2 {
		t.Errorf("failures = %+v, want the 500 and the missing page", res.Failures)
	}
	(*AuditResult)(nil).leaveOut(map[string]string{"/x": "X"}) // nil-safe
}
