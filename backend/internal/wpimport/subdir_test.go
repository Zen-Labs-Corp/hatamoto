package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const subdirWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>Sub</title><link>https://sub.example.test/wp</link><language>en</language>
<wp:base_site_url>https://sub.example.test/wp</wp:base_site_url><wp:base_blog_url>https://sub.example.test/wp</wp:base_blog_url>
<item><title>Hello</title><link>https://sub.example.test/wp/hello/</link><wp:post_id>20</wp:post_id><wp:post_name>hello</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type><wp:post_date_gmt>2025-03-13 22:00:00</wp:post_date_gmt><content:encoded><![CDATA[<p>x</p>]]></content:encoded></item>
<item><title>Chains</title><link>https://sub.example.test/wp/chains/</link><wp:post_id>21</wp:post_id><wp:post_name>chains</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type><wp:post_date_gmt>2025-04-13 22:00:00</wp:post_date_gmt><content:encoded><![CDATA[<p>x</p>]]></content:encoded></item>
<item><title>About</title><link>https://sub.example.test/wp/about/</link><wp:post_id>22</wp:post_id><wp:post_name>about</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type><content:encoded><![CDATA[<p>x</p>]]></content:encoded></item>
</channel></rss>`

// A WordPress that lives in /wp/ links its posts as /wp/<slug>/. The import read
// "wp" as a fixed prefix of the permalink structure, so posts kept /wp/ in their
// pattern while pages moved to the root. The structure is read from home now.
func TestSubdirectoryPermalinkIsReadFromTheSiteAddress(t *testing.T) {
	d, err := ParseWXR(strings.NewReader(subdirWXR), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Site.Permalink != "/%postname%/" {
		t.Errorf("permalink %q, want /%%postname%%/ (the /wp of the site address is not part of it)", d.Site.Permalink)
	}
	if p, _ := PatternFromPermalink(d.Site.Permalink); p != "/{slug}" {
		t.Errorf("pattern %q, want /{slug}", p)
	}
}

// The same over the site's address: WordPress's REST index reports home
// https://<host>/wp, and the posts are linked under it.
func TestSubdirectoryPermalinkOverREST(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := r.URL.Query().Get("rest_route")
		if route == "" {
			route = strings.TrimPrefix(r.URL.Path, "/wp/wp-json")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		switch route {
		case "/", "":
			fmt.Fprintf(w, `{"name":"Sub","url":"%[1]s/wp","home":"%[1]s/wp","namespaces":["wp/v2"]}`, srv.URL)
		case "/wp/v2/types":
			fmt.Fprint(w, `{"post":{"slug":"post","name":"Posts","rest_base":"posts"}}`)
		case "/wp/v2/posts":
			fmt.Fprintf(w, `[{"id":20,"slug":"hello","status":"publish","link":"%[1]s/wp/hello/","title":{"rendered":"Hello"},"content":{"rendered":"<p>x</p>"}},`+
				`{"id":21,"slug":"chains","status":"publish","link":"%[1]s/wp/chains/","title":{"rendered":"Chains"},"content":{"rendered":"<p>x</p>"}}]`, srv.URL)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL + "/wp", AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if d.Site.Permalink != "/%postname%/" {
		t.Errorf("permalink %q, want /%%postname%%/", d.Site.Permalink)
	}
}
