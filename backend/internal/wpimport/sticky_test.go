package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A post WordPress pinned to the top of the blog is named in the scan and the
// report: Hatamoto has no pinned posts, and the flag was dropped silently.
func TestStickyPostsAreReported(t *testing.T) {
	d := &Dump{Items: []Item{
		{ID: "1", Type: "post", Status: wpPublish, Title: "Read first: booking a service", Sticky: true},
		{ID: "2", Type: "post", Status: wpPublish, Title: "Tubeless tyres"},
		{ID: "3", Type: "post", Status: wpTrash, Title: "Old pinned", Sticky: true},
	}}
	noteSticky(d)
	if len(d.Warnings) != 1 || !strings.Contains(d.Warnings[0], `1 post was sticky in WordPress (pinned to the top of the blog): "Read first: booking a service".`) ||
		!strings.Contains(d.Warnings[0], "Hatamoto has no pinned posts") {
		t.Fatalf("warnings: %q", d.Warnings)
	}
	if rep := Scan(d, "test"); !strings.Contains(strings.Join(rep.Warnings, "\n"), "sticky") {
		t.Errorf("the scan does not show it: %q", rep.Warnings)
	}
	none := &Dump{Items: []Item{{ID: "2", Type: "post", Status: wpPublish}}}
	if noteSticky(none); len(none.Warnings) != 0 {
		t.Errorf("no sticky post, warnings %q", none.Warnings)
	}
}

// The REST API sends "sticky" with every post; an export file has
// <wp:is_sticky>1</wp:is_sticky>. Both reach the Item.
func TestStickyFromWXR(t *testing.T) {
	const wxr = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:wp="http://wordpress.org/export/1.2/" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/">
<channel><title>Shop</title><link>https://old.example</link><wp:base_site_url>https://old.example</wp:base_site_url><wp:base_blog_url>https://old.example</wp:base_blog_url>
<item><title>Pinned</title><link>https://old.example/pinned/</link><dc:creator>owner</dc:creator><content:encoded><![CDATA[<p>Hi</p>]]></content:encoded>
<wp:post_id>7</wp:post_id><wp:post_name>pinned</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type><wp:is_sticky>1</wp:is_sticky></item>
<item><title>Plain</title><link>https://old.example/plain/</link><dc:creator>owner</dc:creator><content:encoded><![CDATA[<p>Hi</p>]]></content:encoded>
<wp:post_id>8</wp:post_id><wp:post_name>plain</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type><wp:is_sticky>0</wp:is_sticky></item>
</channel></rss>`
	d, err := ParseWXR(strings.NewReader(wxr), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	sticky := map[string]bool{}
	for _, it := range d.Items {
		sticky[it.Slug] = it.Sticky
	}
	if !sticky["pinned"] || sticky["plain"] {
		t.Errorf("sticky flags %v", sticky)
	}
	if !strings.Contains(strings.Join(d.Warnings, "\n"), `"Pinned"`) {
		t.Errorf("no warning names the sticky post: %q", d.Warnings)
	}
}

// Over REST the flag comes in the post's "sticky" field.
func TestStickyFromREST(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := r.URL.Query().Get("rest_route")
		if route == "" {
			route = strings.TrimPrefix(r.URL.Path, "/wp-json")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		switch route {
		case "/", "":
			fmt.Fprint(w, `{"name":"Pins","url":"http://x","namespaces":["wp/v2"]}`)
		case "/wp/v2/types":
			fmt.Fprint(w, `{"post":{"slug":"post","name":"Posts","rest_base":"posts"}}`)
		case "/wp/v2/posts":
			fmt.Fprint(w, `[{"id":1,"slug":"pinned","status":"publish","sticky":true,"link":"http://x/pinned/","title":{"rendered":"Pinned &amp; first"},"content":{"rendered":"<p>x</p>"}},`+
				`{"id":2,"slug":"b","status":"publish","sticky":false,"link":"http://x/b/","title":{"rendered":"B"},"content":{"rendered":"<p>x</p>"}}]`)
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
	if len(d.Items) != 2 || !d.Items[0].Sticky || d.Items[1].Sticky {
		t.Fatalf("items %+v", d.Items)
	}
	if w := strings.Join(Scan(d, "test").Warnings, "\n"); !strings.Contains(w, `"Pinned & first"`) {
		t.Errorf("the scan does not name the sticky post: %q", w)
	}
}
