//go:build integration

package app

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// An export file names no posts page, so `import wordpress --wxr` imported the
// page that shows the blog as an empty page and left the blog at its default
// address. The old site's public REST index names it: the page becomes the
// blog's address instead.
func TestWordPressWXRPostsPageFromTheLiveSite_Integration(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/wp-json/":
			fmt.Fprint(w, `{"name":"Old","show_on_front":"page","page_on_front":2,"page_for_posts":5}`)
		case "/wp-json/wp/v2/pages/5":
			fmt.Fprint(w, `{"slug":"pp-news"}`)
		default:
			http.NotFound(w, q)
		}
	}))
	t.Cleanup(srv.Close)
	base := srv.URL
	page := func(id, slug, link, body string) string {
		return `<item><title>` + slug + `</title><link>` + link + `</link><content:encoded><![CDATA[` + body + `]]></content:encoded>
<wp:post_id>` + id + `</wp:post_id><wp:post_name>` + slug + `</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>`
	}
	wxr := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>Old</title><link>` + base + `</link><wp:base_site_url>` + base + `</wp:base_site_url><wp:base_blog_url>` + base + `</wp:base_blog_url>` +
		page("2", "pp-home", base+"/", "<p>Welcome.</p>") +
		page("5", "pp-news", base+"/pp-news/", "") +
		`<item><title>First post</title><link>` + base + `/pp-first/</link><content:encoded><![CDATA[<p>Hello.</p>]]></content:encoded>
<wp:post_id>9</wp:post_id><wp:post_name>pp-first</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type></item>` +
		`</channel></rss>`
	file := filepath.Join(t.TempDir(), "export.xml")
	if err := os.WriteFile(file, []byte(wxr), 0o600); err != nil {
		t.Fatal(err)
	}

	r := newWPRig(t, base)
	var out bytes.Buffer
	args := []string{"--wxr", file, "--allow-private-hosts", "--no-seo-live", "--no-probe-redirects"}
	if err := runImportWordPress(r.ctx, r.db, r.cfg, args, quietLogger(), &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if n := r.str(`SELECT count(*)::text FROM hatamoto_entities WHERE slug = 'pp-news'`); n != "0" {
		t.Errorf("the posts page was imported as a page (%s rows)\n%s", n, out.String())
	}
	if got := r.str(`SELECT COALESCE(settings->>'archive_path', '') FROM hatamoto_entity_schemas WHERE slug = 'post'`); got != "/pp-news" && got != "/pp-news/" {
		t.Errorf("blog address = %q, want /pp-news", got)
	}
}
