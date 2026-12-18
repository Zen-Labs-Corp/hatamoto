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

// A WordPress site on plain permalinks links its posts as /?p=12 and its pages
// as /?page_id=7. A redirect rule matches the path only, so after the move
// every one of those addresses showed the home page. They now answer with a
// 301 to the page the import made from that post or page.
func TestWordPressPlainLinksForward_Integration(t *testing.T) {
	const base = "https://plain.example.test"
	item := func(id, kind, slug, link string) string {
		return `<item><title>` + slug + `</title><link>` + link + `</link><content:encoded><![CDATA[<p>` + slug + ` text.</p>]]></content:encoded>
<wp:post_id>` + id + `</wp:post_id><wp:post_name>` + slug + `</wp:post_name><wp:status>publish</wp:status><wp:post_type>` + kind + `</wp:post_type>
<wp:post_date_gmt>2025-03-01 09:00:00</wp:post_date_gmt></item>`
	}
	wxr := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>Plain</title><link>` + base + `</link><wp:base_site_url>` + base + `</wp:base_site_url><wp:base_blog_url>` + base + `</wp:base_blog_url>` +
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
	for target, want := range map[string]string{"/?p=12": "first-plain-post", "/?page_id=7": "plain-about"} {
		rec := get(target)
		loc := rec.Header().Get("Location")
		if rec.Code != http.StatusMovedPermanently || !strings.Contains(loc, "/"+want) {
			t.Errorf("GET %s = %d -> %q, want 301 to the page made from it (%s)\n%s", target, rec.Code, loc, want, out.String())
		}
	}
	// An id the import does not know is the home page, as before.
	if rec := get("/?p=999"); rec.Code != http.StatusOK {
		t.Errorf("GET /?p=999 = %d, want the home page", rec.Code)
	}
}
