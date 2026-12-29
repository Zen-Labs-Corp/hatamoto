package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// hiddenWP is a WordPress with a post type whose "Show in REST API" is off
// (CPT UI allows it): the REST API does not list it, the core sitemap does.
func hiddenWP(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := r.URL.Query().Get("rest_route")
		if route == "" {
			route = strings.TrimPrefix(r.URL.Path, "/wp-json")
		}
		base := srv.URL
		switch r.URL.Path {
		case "/wp-sitemap.xml":
			fmt.Fprintf(w, `<?xml version="1.0"?><sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`+
				`<sitemap><loc>%[1]s/wp-sitemap-posts-post-1.xml</loc></sitemap>`+
				`<sitemap><loc>%[1]s/wp-sitemap-posts-testimonial-1.xml</loc></sitemap>`+
				`<sitemap><loc>%[1]s/wp-sitemap-taxonomies-category-1.xml</loc></sitemap></sitemapindex>`, base)
			return
		case "/wp-sitemap-posts-post-1.xml":
			fmt.Fprintf(w, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>%s/a/</loc></url></urlset>`, base)
			return
		case "/wp-sitemap-posts-testimonial-1.xml":
			fmt.Fprintf(w, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>%[1]s/kind-words/great-service/</loc></url>`+
				`<url><loc>%[1]s/kind-words/friendly-rides/</loc></url></urlset>`, base)
			return
		case "/wp-sitemap-taxonomies-category-1.xml":
			fmt.Fprintf(w, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>%s/category/news/</loc></url></urlset>`, base)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		switch route {
		case "/", "":
			fmt.Fprintf(w, `{"name":"Hidden","url":%q,"namespaces":["wp/v2"]}`, base)
		case "/wp/v2/types":
			fmt.Fprint(w, `{"post":{"slug":"post","name":"Posts","rest_base":"posts"},"page":{"slug":"page","name":"Pages","rest_base":"pages"}}`)
		case "/wp/v2/taxonomies":
			fmt.Fprint(w, `{"category":{"slug":"category","rest_base":"categories"}}`)
		case "/wp/v2/posts":
			fmt.Fprintf(w, `[{"id":1,"slug":"a","status":"publish","link":"%s/a/","title":{"rendered":"A"},"content":{"rendered":"<p>x</p>"}}]`, base)
		case "/wp/v2/pages", "/wp/v2/categories", "/wp/v2/users", "/wp/v2/media":
			fmt.Fprint(w, `[]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A post type WordPress publishes but hides from the REST API vanished on an
// import from the site's address, and the URL audit gave its old addresses no
// reason. The scan now names it and points at the export file, and the audit
// says why its addresses answer 404.
func TestRESTScanNamesTypesHiddenFromREST(t *testing.T) {
	srv := hiddenWP(t)
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	w := strings.Join(Scan(d, "test").Warnings, "\n")
	for _, want := range []string{`The old sitemap lists 2 "testimonial" entries (such as /kind-words/`, `does not show the type "testimonial"`, "import an export file instead"} {
		if !strings.Contains(w, want) {
			t.Errorf("warnings %q lack %q", w, want)
		}
	}
	if strings.Contains(w, `"category"`) || strings.Contains(w, `"post"`) {
		t.Errorf("a type or taxonomy the REST API lists is named: %q", w)
	}
	res := &AuditResult{Failures: []AuditFailure{
		{URL: "/kind-words/great-service/", Status: 404, Reason: "answers 404"},
		{URL: "/gone/", Status: 404, Reason: "answers 404"},
	}}
	res.explainHiddenTypes(d.HiddenTypeURLs)
	if got := res.Failures[0].Reason; !strings.Contains(got, `does not show the type "testimonial"`) {
		t.Errorf("audit reason %q", got)
	}
	if got := res.Failures[1].Reason; got != "answers 404" {
		t.Errorf("an unrelated address got %q", got)
	}
}

func TestSitemapType(t *testing.T) {
	for loc, want := range map[string]string{
		"https://x/wp-sitemap-posts-testimonial-1.xml":                 "testimonial",
		"https://x/wp-sitemap-posts-group_ride-2.xml":                  "group_ride",
		"https://x/wp-sitemap-taxonomies-category-1.xml":               "",
		"https://x/wp-sitemap-users-1.xml":                             "",
		"https://x/?sitemap=posts&sitemap-subtype=testimonial&paged=1": "testimonial",
		"https://x/?sitemap=taxonomies&sitemap-subtype=category":       "",
		"https://x/testimonial-sitemap.xml":                            "testimonial",
		"https://x/testimonial-sitemap2.xml":                           "testimonial",
		"https://x/author-sitemap.xml":                                 "",
		"https://x/post_tag-sitemap.xml":                               "",
		"https://x/sitemap.xml":                                        "",
	} {
		if got := sitemapType(loc); got != want {
			t.Errorf("%s: %q, want %q", loc, got, want)
		}
	}
}
