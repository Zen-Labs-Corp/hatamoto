//go:build integration

package wpimport

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/redirect"
)

// Two library files and a page whose images link to their attachment pages,
// once by the page address (a classic gallery's default) and once by
// ?attachment_id= (plain permalinks).
const attachmentPagesWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Workshop</title><link>https://old.example.test</link><language>en-US</language>
 <wp:base_site_url>https://old.example.test</wp:base_site_url>
 <item><title>gcx-chain</title><link>https://old.example.test/gcx-chain/</link>
  <wp:post_id>40</wp:post_id><wp:post_name>gcx-chain</wp:post_name><wp:status>inherit</wp:status><wp:post_type>attachment</wp:post_type>
  <wp:attachment_url>https://old.example.test/wp-content/uploads/2026/12/gcx-chain.jpg</wp:attachment_url></item>
 <item><title>gcx-brakes</title><link>https://old.example.test/gcx-brakes/</link>
  <wp:post_id>39</wp:post_id><wp:post_name>gcx-brakes</wp:post_name><wp:status>inherit</wp:status><wp:post_type>attachment</wp:post_type>
  <wp:attachment_url>https://old.example.test/wp-content/uploads/2026/12/gcx-brakes.jpg</wp:attachment_url></item>
 <item><title>Inside the shop</title><link>https://old.example.test/gcx-inside/</link>
  <content:encoded><![CDATA[<p>This month:</p>
<figure class="gallery-item"><a href="https://old.example.test/gcx-chain/"><img src="https://old.example.test/wp-content/uploads/2026/12/gcx-chain-150x150.jpg" alt="A clean chain" /></a></figure>
<figure class="gallery-item"><a href="https://old.example.test/?attachment_id=39"><img src="https://old.example.test/wp-content/uploads/2026/12/gcx-brakes-150x150.jpg" alt="New pads" /></a></figure>]]></content:encoded>
  <wp:post_id>91</wp:post_id><wp:post_name>gcx-inside</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
</channel></rss>`

// A link to an attachment page points at the imported file, and the old page
// address gets a redirect to it: the page was never imported, and WordPress 6.4
// and later itself answers it with the file. On main both links ended on
// "page not found" and the old site check counted them "not imported".
func TestAttachmentPageLinksLeadToTheFile_Integration(t *testing.T) {
	e := newACFEnv(t, attachmentPagesWXR)
	cleanup := func() {
		_, _ = e.db.Pool().Exec(e.ctx, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/gcx-%'`)
	}
	cleanup()
	t.Cleanup(cleanup)
	r := e.run()
	if err := r.importRedirects(e.ctx); err != nil {
		t.Fatal(err)
	}

	chain := r.mediaURL(e.ctx, e.srv.URL+"/wp-content/uploads/2026/12/gcx-chain.jpg")
	brakes := r.mediaURL(e.ctx, e.srv.URL+"/wp-content/uploads/2026/12/gcx-brakes.jpg")
	if !strings.HasPrefix(chain, "/media/") || !strings.HasPrefix(brakes, "/media/") {
		t.Fatalf("library not imported: %q %q", chain, brakes)
	}
	content, _ := e.attrs("91")["content"].(string)
	for _, want := range []string{`href="` + chain + `"`, `href="` + brakes + `"`} {
		if !strings.Contains(content, want) {
			t.Errorf("content lacks %s:\n%s", want, content)
		}
	}
	for _, bad := range []string{"gcx-chain/", "attachment_id"} {
		if strings.Contains(content, bad) {
			t.Errorf("content still links the attachment page (%s):\n%s", bad, content)
		}
	}
	list, _, err := e.d.Redirects.ListRedirects(e.ctx, redirect.RedirectListParams{Search: "/gcx-", PerPage: 10})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, x := range list {
		got[x.SourcePath] = x.TargetURL
	}
	if got["/gcx-chain"] != chain {
		t.Errorf("redirect /gcx-chain -> %q, want %q (all: %v)", got["/gcx-chain"], chain, got)
	}
	if len(r.unresolvedOrder) != 0 {
		t.Errorf("attachment pages left for the old site check: %v", r.unresolvedOrder)
	}
}
