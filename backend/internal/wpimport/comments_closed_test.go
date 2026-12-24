package wpimport

import (
	"strings"
	"testing"
)

// Both states of "Allow comments" are read from an export file.
func TestParseWXRCommentStatus(t *testing.T) {
	item := func(id, status string) string {
		return `<item><title>` + id + `</title><wp:post_id>` + id + `</wp:post_id><wp:post_name>p` + id + `</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>` + status + `</item>`
	}
	d, err := ParseWXR(strings.NewReader(`<?xml version="1.0"?><rss xmlns:wp="http://wordpress.org/export/1.2/"><channel><title>T</title><link>https://old.example</link>`+
		item("1", "<wp:comment_status>closed</wp:comment_status>")+item("2", "<wp:comment_status>open</wp:comment_status>")+item("3", "")+`</channel></rss>`), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false, false} {
		if got := d.Items[i].CommentsClosed; got != want {
			t.Errorf("item %s: closed = %v, want %v", d.Items[i].ID, got, want)
		}
	}
}
