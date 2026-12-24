package wpimport

import (
	"strings"
	"testing"
)

// The usual wrong files get an answer that says what to do.
func TestParseWXRWrongFiles(t *testing.T) {
	const head = `<?xml version="1.0"?><rss xmlns:wp="http://wordpress.org/export/1.2/"><channel><title>Bakery</title>`
	const site = `<wp:base_site_url>https://old.example</wp:base_site_url>`
	for name, c := range map[string]struct{ in, want string }{
		"zip":                {"PK\x03\x04rest", "unpack it first"},
		"gzip":               {"\x1f\x8b\x08rest", "unpack it first"},
		"cut inside an item": {head + site + `<item><title>Media page</title><wp:post_id>9`, `cut short: it ends in the middle of item 1 "Media page"`},
		"cut between items":  {head + site + `<item><title>A</title><wp:post_type>post</wp:post_type></item>`, "cut short: it ends (line 1)"},
		"RSS feed":           {head + `<link>https://old.example</link><item><title>News</title><link>https://old.example/news/</link></item></channel></rss>`, "this is an RSS feed"},
	} {
		_, err := ParseWXR(strings.NewReader(c.in), WXROptions{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	if _, err := ParseWXR(strings.NewReader(head+site+`</channel></rss>`), WXROptions{}); err != nil {
		t.Errorf("an export with nothing in it: %v", err)
	}
	if _, err := ParseWXR(strings.NewReader(head+`<wp:wxr_version>1.2</wp:wxr_version></channel></rss>`), WXROptions{}); err != nil {
		t.Errorf("an export without a site address: %v", err)
	}
}
