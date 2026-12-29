package wpimport

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// postsPageSite is an old WordPress site whose REST index names page 5 as the
// posts page and page 2 as the front page; page 5's slug is slug.
func postsPageSite(t *testing.T, slug string, index bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch {
		case q.URL.Path == "/wp-json/" && index:
			// A site with large plugins lists megabytes of routes unless asked for fields.
			routes := strings.Repeat("x", 17<<20)
			if q.URL.Query().Get("_fields") != "" {
				routes = ""
			}
			fmt.Fprintf(w, `{"name":"Old","show_on_front":"page","page_on_front":2,"page_for_posts":5,"timezone_string":"Australia/Hobart","routes":%q}`, routes)
		case q.URL.Path == "/wp-json/wp/v2/pages/5":
			fmt.Fprintf(w, `{"slug":%q}`, slug)
		default:
			http.NotFound(w, q)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func postsPageWXR(base string) string {
	item := func(id, slug, link, body string) string {
		return `<item><title>` + strings.ToUpper(slug[:1]) + slug[1:] + `</title><link>` + link + `</link><content:encoded><![CDATA[` + body + `]]></content:encoded>
<wp:post_id>` + id + `</wp:post_id><wp:post_name>` + slug + `</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>`
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>Old</title><link>` + base + `</link><wp:base_site_url>` + base + `</wp:base_site_url><wp:base_blog_url>` + base + `</wp:base_blog_url>` +
		item("2", "home", base+"/", "<p>Welcome.</p>") +
		item("5", "news", base+"/news/", "") +
		item("6", "about", base+"/about/", "<p>About.</p>") +
		`</channel></rss>`
}

// An export file names no posts page, so the import asks the old site's public
// REST index, and uses the answer only when the export holds that page under
// the same slug.
func TestPostsPageFromTheLiveSite(t *testing.T) {
	cases := []struct {
		name  string
		slug  string
		index bool
		want  int
	}{
		{"the index names it", "news", true, 5},
		{"another page has that id on the live site", "blog", true, 0},
		{"the site does not list it", "news", false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := postsPageSite(t, tc.slug, tc.index)
			dump, err := ParseWXR(strings.NewReader(postsPageWXR(srv.URL)), WXROptions{})
			if err != nil {
				t.Fatal(err)
			}
			c, err := NewClient(ClientOptions{URL: srv.URL, AllowPrivate: true})
			if err != nil {
				t.Fatal(err)
			}
			r := &Runner{opts: Options{AllowPrivate: true, Progress: func(string, string) {}}, dump: dump, res: &Result{}, client: c}
			r.postsPageLive(t.Context())
			if got := r.dump.Site.PostsPageID; got != tc.want {
				t.Fatalf("posts page = %d, want %d", got, tc.want)
			}
			if r.dump.Site.ShowOnFront != "page" || r.dump.Site.FrontPageID != 2 {
				t.Errorf("front page = %q %d, want page 2", r.dump.Site.ShowOnFront, r.dump.Site.FrontPageID)
			}
			wantZone, wantWarnings := "Australia/Hobart", 0
			if !tc.index {
				wantZone, wantWarnings = "", 1
			}
			if r.dump.Site.Timezone != wantZone || len(r.res.Warnings) != wantWarnings {
				t.Errorf("time zone %q, warnings %q", r.dump.Site.Timezone, r.res.Warnings)
			}
			if tc.want != 0 {
				if pp := r.postsPage(); pp == nil || pp.Slug != "news" {
					t.Errorf("postsPage() = %+v, want the news page", pp)
				}
			}
		})
	}
}
