//go:build integration

package app

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/server"
)

// A WordPress site on plain permalinks links its posts as /?p=12, its pages
// as /?page_id=7, and its category and tag archives as /?cat=3 and
// /?tag=news. A redirect rule matches the path only, so after the move every
// one of those addresses showed the home page. They now answer with a 301 to
// the page or archive the import made from that post, page or term.
func TestWordPressPlainLinksForward_Integration(t *testing.T) {
	const base = "https://plain.example.test"
	item := func(id, kind, slug, link string) string {
		return `<item><title>` + slug + `</title><link>` + link + `</link><content:encoded><![CDATA[<p>` + slug + ` text.</p>]]></content:encoded>
<wp:post_id>` + id + `</wp:post_id><wp:post_name>` + slug + `</wp:post_name><wp:status>publish</wp:status><wp:post_type>` + kind + `</wp:post_type>
<wp:post_date_gmt>2025-03-01 09:00:00</wp:post_date_gmt>
<category domain="category" nicename="plain-news"><![CDATA[Plain news]]></category><category domain="post_tag" nicename="plain-bikes"><![CDATA[Plain bikes]]></category></item>`
	}
	wxr := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>Plain</title><link>` + base + `</link><wp:base_site_url>` + base + `</wp:base_site_url><wp:base_blog_url>` + base + `</wp:base_blog_url>
<wp:category><wp:term_id>3</wp:term_id><wp:category_nicename>plain-news</wp:category_nicename><wp:category_parent></wp:category_parent><wp:cat_name><![CDATA[Plain news]]></wp:cat_name></wp:category>
<wp:tag><wp:term_id>5</wp:term_id><wp:tag_slug>plain-bikes</wp:tag_slug><wp:tag_name><![CDATA[Plain bikes]]></wp:tag_name></wp:tag>` +
		item("12", "post", "first-plain-post", base+"/?p=12") +
		item("7", "page", "plain-about", base+"/?page_id=7") +
		`</channel></rss>`
	file := filepath.Join(t.TempDir(), "plain.xml")
	if err := os.WriteFile(file, []byte(wxr), 0o600); err != nil {
		t.Fatal(err)
	}
	r := newWPRig(t, base)
	var out bytes.Buffer
	if err := runImportWordPress(r.ctx, r.db, r.cfg, []string{"--wxr", file, "--no-seo-live", "--no-probe-redirects"}, quietLogger(), &out); err != nil {
		t.Logf("import: %v", err) // the report may list the old addresses it could not audit
	}

	h := server.New(r.cfg, r.db, quietLogger()).Handler()
	get := func(target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Host = "new-site.example.test"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for target, want := range map[string]string{
		"/?p=12": "first-plain-post", "/?page_id=7": "plain-about",
		"/?cat=3": "category/plain-news", "/?category_name=plain-news": "category/plain-news",
		"/?tag=plain-bikes": "tag/plain-bikes", "/?tag_id=5": "tag/plain-bikes",
		"/?cat=3&paged=2": "category/plain-news",
	} {
		rec := get(target)
		loc := rec.Header().Get("Location")
		if rec.Code != http.StatusMovedPermanently || !strings.Contains(loc, "/"+want) {
			t.Errorf("GET %s = %d -> %q, want 301 to the page made from it (%s)\n%s", target, rec.Code, loc, want, out.String())
		}
	}
	// An id or slug the import does not know is the home page, as before, and
	// so is a query of several tags, which no one archive shows.
	for _, target := range []string{"/?p=999", "/?cat=999", "/?tag=no-such-tag", "/?tag=plain-bikes,plain-news"} {
		if rec := get(target); rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d -> %q, want the home page", target, rec.Code, rec.Header().Get("Location"))
		}
	}
}
