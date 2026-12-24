//go:build integration

package wpimport

import (
	"context"
	"strings"
	"testing"
)

// A post on a site with plain permalinks, in a category and a tag, linking to
// the home page and to its category's archive the way such a site does.
const plainTermLinksWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Plain terms</title><link>https://old.example.test</link><language>en-US</language>
 <wp:base_site_url>https://old.example.test</wp:base_site_url>
 <wp:category><wp:term_id>3</wp:term_id><wp:category_nicename>ptl-news</wp:category_nicename><wp:category_parent></wp:category_parent><wp:cat_name><![CDATA[PTL News]]></wp:cat_name></wp:category>
 <wp:tag><wp:term_id>5</wp:term_id><wp:tag_slug>ptl-bikes</wp:tag_slug><wp:tag_name><![CDATA[PTL Bikes]]></wp:tag_name></wp:tag>
 <item><title>Spring service</title><link>https://old.example.test/?p=10</link>
  <content:encoded><![CDATA[<p>Back to <a href="https://old.example.test/">the shop</a>, or read <a href="https://old.example.test/?cat=3">all news</a>.</p>]]></content:encoded>
  <wp:post_id>10</wp:post_id><wp:post_name>ptl-spring-service</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type>
  <wp:post_date_gmt>2025-03-01 09:00:00</wp:post_date_gmt>
  <category domain="category" nicename="ptl-news"><![CDATA[PTL News]]></category>
  <category domain="post_tag" nicename="ptl-bikes"><![CDATA[PTL Bikes]]></category></item>
</channel></rss>`

// Over the site's address, WordPress gives each term of a plain-permalink site
// a link such as /?cat=3, whose path is "/". The importer used to record that
// path as the old address of the archive, so every link to the home page, and
// every ?cat= link, pointed at the last archive it mapped. Now those links are
// left for the site to forward, and the import records each term's WordPress
// id so that it can.
func TestPlainPermalinkTermLinks_Integration(t *testing.T) {
	e := newACFEnv(t, plainTermLinksWXR)
	t.Cleanup(func() {
		_, _ = e.db.Pool().Exec(e.ctx, `DELETE FROM hatamoto_terms WHERE slug IN ('ptl-news', 'ptl-bikes')`)
	})
	// The links WordPress's REST API gives these terms on plain permalinks.
	for i, term := range e.dump.Terms {
		switch term.Taxonomy {
		case "category":
			e.dump.Terms[i].Link = e.srv.URL + "/?cat=3"
		case "post_tag":
			e.dump.Terms[i].Link = e.srv.URL + "/?tag=ptl-bikes"
		}
	}
	r, err := NewRunner(e.d, e.store, e.dump, Options{AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.run, err = e.store.StartRun(e.ctx, RunRunning, nil); err != nil {
		t.Fatal(err)
	}
	r.state = &SiteState{Mode: ModeExisting}
	// acfEnv.run leaves the terms out; the archives are what this is about.
	for _, step := range []func(context.Context) error{r.schemasStep, r.importTerms, r.contentStep, r.linksStep} {
		if err := step(e.ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.res.Errors) > 0 || r.res.Terms != 2 {
		t.Fatalf("terms=%d errors=%+v", r.res.Terms, r.res.Errors)
	}

	body, _ := e.attrs("10")["content"].(string)
	for _, want := range []string{`href="/"`, `href="/?cat=3"`} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %s:\n%s", want, body)
		}
	}
	for _, bad := range []string{"/category/", "/tag/"} {
		if strings.Contains(body, bad) {
			t.Errorf("a link was sent to an archive (%s):\n%s", bad, body)
		}
	}

	n := e.count(`SELECT count(*) FROM hatamoto_import_map m JOIN hatamoto_terms t ON t.id = m.target_id
		WHERE m.source = $1 AND m.kind = 'term_id'
		  AND ((m.source_id = 'category:3' AND t.slug = 'ptl-news') OR (m.source_id = 'post_tag:5' AND t.slug = 'ptl-bikes'))`, e.store.Ref())
	if n != 2 {
		t.Errorf("term id rows = %d, want category:3 and post_tag:5 mapped to their terms", n)
	}
}
