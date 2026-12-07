package mcpserver

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// search returns summaries, which have no body; entities_get is the staff read
// and keeps the body, so it must not go through the teaser.
func TestAccessTeaser_MCPPublicRead(t *testing.T) {
	e := &entity.Entity{
		ID: uuid.New(), Name: "Gated", Slug: "gated", Status: entity.StatusPublished,
		Attributes: []byte(`{"access":"paid","content":"<p>Open.</p><hr class=\"hm-cut\"><p>Secret gated sentence.</p>"}`),
	}
	sum := (&Server{}).summary(context.Background(), e, false)
	b, err := jsonx.Marshal(sum)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"Secret", "Open.", "content", "attributes", "access"} {
		if strings.Contains(string(b), bad) {
			t.Errorf("search summary contains %q: %s", bad, b)
		}
	}

	src, err := os.ReadFile("tools_content.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)name: "entities_get".*?\n\t\}\)`).Find(src)
	if m == nil {
		m = regexp.MustCompile(`(?s)name: "entities_get".*?out\["url"\]`).Find(src)
	}
	if m == nil || strings.Contains(string(m), "TeaserOf") || !strings.Contains(string(m), `"entity": e`) {
		t.Errorf("entities_get must return the stored entity untouched: %s", m)
	}
}
