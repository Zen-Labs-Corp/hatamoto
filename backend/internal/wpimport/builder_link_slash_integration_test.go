//go:build integration

package wpimport

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

// An Elementor page whose button and text link to another page of the site.
// Like Elementor, the body holds a plain copy of the widgets.
const builderSlashWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Slash</title><link>https://old.example.test</link><language>en-US</language>
 <wp:base_site_url>https://old.example.test</wp:base_site_url>
 <item><title>Visit</title><link>https://old.example.test/bls-visit/</link><content:encoded><![CDATA[<p>Twelve Mill Lane.</p>]]></content:encoded>
  <wp:post_id>3</wp:post_id><wp:post_name>bls-visit</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
 <item><title>Book</title><link>https://old.example.test/bls-book/</link><content:encoded><![CDATA[<a href="https://old.example.test/bls-visit/">Find us</a>
<p>Read <a href="https://old.example.test/bls-visit/#map">the map</a> first.</p>]]></content:encoded>
  <wp:post_id>4</wp:post_id><wp:post_name>bls-book</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>
  <wp:postmeta><wp:meta_key>_elementor_edit_mode</wp:meta_key><wp:meta_value><![CDATA[builder]]></wp:meta_value></wp:postmeta>
  <wp:postmeta><wp:meta_key>_elementor_data</wp:meta_key><wp:meta_value><![CDATA[[{"id":"a1","elType":"section","settings":{},"elements":[{"id":"b1","elType":"column","settings":{"_column_size":100},"elements":[
   {"id":"c1","elType":"widget","widgetType":"button","settings":{"text":"Find us","link":{"url":"https://old.example.test/bls-visit/"}},"elements":[]},
   {"id":"d1","elType":"widget","widgetType":"text-editor","settings":{"editor":"<p>Read <a href=\"https://old.example.test/bls-visit/#map\">the map</a> first.</p>"},"elements":[]}]}]}]]]></wp:meta_value></wp:postmeta></item>
</channel></rss>`

// With the trailing slash on, the links of an imported builder layout point at
// the slash form of the page, as the links of a body do once rendered: the
// layout's links are stored as written and the renderer does not resolve them.
func TestBuilderLayoutLinksUseTheTrailingSlash_Integration(t *testing.T) {
	e := newACFEnv(t, builderSlashWXR)
	cfg, err := e.d.Site.Get(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	was := cfg.TrailingSlash()
	if err := e.d.Site.SetTrailingSlash(e.ctx, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.d.Site.SetTrailingSlash(e.ctx, was) })
	e.run()

	doc := e.pageDoc("4")
	if doc == nil {
		t.Fatalf("no page_doc: %v", e.attrs("4"))
	}
	b, err := jsonx.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`"/bls-visit/"`, `href=\"/bls-visit/#map\"`} {
		if !strings.Contains(s, want) {
			t.Errorf("page_doc lacks %s:\n%s", want, s)
		}
	}
	for _, bad := range []string{`"/bls-visit"`, `/bls-visit#map`} {
		if strings.Contains(s, bad) {
			t.Errorf("page_doc still links %s:\n%s", bad, s)
		}
	}
}
