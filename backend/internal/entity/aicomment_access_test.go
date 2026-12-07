package entity

import (
	"strings"
	"testing"
)

// The comment for AI crawlers is built from facts, never from the body.
func TestAccessTeaser_AICrawlerCopy(t *testing.T) {
	src := AICommentSource{
		Slug: "post", Name: "Gated post", SchemaSlug: "post",
		Attributes: []byte(`{"access":"members","content":"<p>Open.</p><hr class=\"hm-cut\"><p>Secret gated sentence.</p>","body":"Secret gated sentence."}`),
	}
	got := GenerateAICrawlerComment(src, "Acme", "https://example.com")
	if got == "" {
		t.Fatal("empty comment")
	}
	for _, bad := range []string{"Secret", "Open.", "hm-cut"} {
		if strings.Contains(got, bad) {
			t.Errorf("comment contains %q:\n%s", bad, got)
		}
	}
}
