package wpimport

import (
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

const controlCharsWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Old site</title><link>https://cc.example.test</link>
 <item><title>Pasted` + "\x0b" + `from a word processor</title><wp:post_id>7</wp:post_id><wp:post_name>pasted</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type>
  <content:encoded><![CDATA[<p>One` + "\x0b" + `two` + "\x08" + ` three ` + "\x00" + `four.</p>]]></content:encoded></item>
</channel></rss>`

// A WXR with control characters in it (WordPress exports them as typed) is
// read with the characters dropped, instead of failing as a whole.
func TestParseWXRDropsControlCharacters(t *testing.T) {
	// One byte per read: the filter must not depend on how the input is cut.
	d, err := ParseWXR(iotest.OneByteReader(strings.NewReader(controlCharsWXR)), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Items) != 1 {
		t.Fatalf("items %d, want 1", len(d.Items))
	}
	p := d.Items[0]
	if p.Title != "Pastedfrom a word processor" || p.Content != "<p>Onetwo three four.</p>" {
		t.Errorf("title %q content %q", p.Title, p.Content)
	}
}

func TestXMLCharFilterKeepsTextAndWhitespace(t *testing.T) {
	in := "a\tb\nc\r\x01d\x1fé\x7f"
	got, err := io.ReadAll(&xmlCharFilter{r: strings.NewReader(in)})
	if err != nil || string(got) != "a\tb\nc\rdé\x7f" {
		t.Errorf("got %q, %v", got, err)
	}
}

// A WXR that still cannot be read names the item the parse stopped in.
func TestParseWXRErrorNamesTheItem(t *testing.T) {
	bad := controlCharsWXR[:strings.Index(controlCharsWXR, "<wp:post_name>")] // cut off inside the item
	_, err := ParseWXR(strings.NewReader(bad), WXROptions{})
	if err == nil || !strings.Contains(err.Error(), `item 1 "Pastedfrom a word processor" (post id 7)`) {
		t.Errorf("err = %v, want it to name item 1 and its title and id", err)
	}
}
