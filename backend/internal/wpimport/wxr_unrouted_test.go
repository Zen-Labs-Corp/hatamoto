package wpimport

import (
	"strings"
	"testing"
)

func unroutedItem(id, typ, status, link string) string {
	return `<item><title>Item ` + id + `</title><link>` + link + `</link><content:encoded><![CDATA[<p>x</p>]]></content:encoded>
<wp:post_id>` + id + `</wp:post_id><wp:post_name>item-` + id + `</wp:post_name><wp:status>` + status + `</wp:status>
<wp:post_type>` + typ + `</wp:post_type></item>`
}

func unroutedWXR(items ...string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>Site</title><link>https://example.com</link><wp:wxr_version>1.2</wp:wxr_version>
<wp:base_site_url>https://example.com</wp:base_site_url>` + strings.Join(items, "") + `</channel></rss>`
}

func typesOf(d *Dump) map[string]int {
	n := map[string]int{}
	for _, it := range d.Items {
		n[it.Type]++
	}
	return n
}

// Popups and builder parts link as ?post_type=x&p=N or ?x=slug in a WXR: on a
// site with pretty permalinks they are not public and must not become pages.
func TestParseWXRDropsUnroutedTypes(t *testing.T) {
	d, err := ParseWXR(strings.NewReader(unroutedWXR(
		unroutedItem("1", "page", "publish", "https://example.com/"),
		unroutedItem("2", "page", "publish", "https://example.com/about/"),
		unroutedItem("3", "popup", "publish", "https://example.com/?post_type=popup&p=3"),
		unroutedItem("4", "popup", "publish", "https://example.com/?post_type=popup&p=4"),
		unroutedItem("5", "uncodeblock", "publish", "https://example.com/?uncodeblock=footer"),
		unroutedItem("6", "service", "publish", "https://example.com/services/gutters/"),
		unroutedItem("7", "service", "publish", "https://example.com/?post_type=service&p=7"),
		unroutedItem("8", "case_study", "draft", "https://example.com/?post_type=case_study&p=8"),
	)), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	got := typesOf(d)
	if got["popup"] != 0 || got["uncodeblock"] != 0 {
		t.Errorf("unrouted types imported: %v", got)
	}
	if got["service"] != 2 || got["page"] != 2 || got["case_study"] != 1 {
		t.Errorf("routed or undecided types dropped: %v", got)
	}
	for _, ct := range d.Detect.CustomTypes {
		if ct.Slug == "popup" || ct.Slug == "uncodeblock" {
			t.Errorf("custom type %q still detected", ct.Slug)
		}
	}
	for _, u := range d.OldURLs {
		if strings.Contains(u, "popup") || strings.Contains(u, "uncodeblock") {
			t.Errorf("old URL of a dropped item left for the audit: %s", u)
		}
	}
	w := strings.Join(d.Warnings, "\n")
	if !strings.Contains(w, "2 popup items not imported") || !strings.Contains(w, "1 uncodeblock items not imported") {
		t.Errorf("warnings do not name the dropped types: %q", w)
	}
}

// With plain permalinks every page links with a query too, so nothing can be
// told apart and every type is kept.
func TestParseWXRKeepsTypesWithPlainPermalinks(t *testing.T) {
	d, err := ParseWXR(strings.NewReader(unroutedWXR(
		unroutedItem("1", "page", "publish", "https://example.com/"),
		unroutedItem("2", "page", "publish", "https://example.com/?page_id=2"),
		unroutedItem("3", "popup", "publish", "https://example.com/?post_type=popup&p=3"),
	)), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := typesOf(d); got["popup"] != 1 {
		t.Errorf("plain permalinks: popup dropped: %v", got)
	}
}
