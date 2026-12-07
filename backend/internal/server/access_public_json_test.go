package server

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// The public content JSON never carries a body, gated or not.
func TestAccessTeaser_PublicJSON(t *testing.T) {
	t.Parallel()
	e := &entity.Entity{
		ID: uuid.New(), Name: "Hello", Slug: "hello",
		Attributes: jsontext.Value(`{"access":"members","excerpt":"Short","content":"<p>Open.</p><hr class=\"hm-cut\"><p>Secret gated sentence.</p>","body":"Secret gated sentence.","page_doc":{"v":2}}`),
	}
	b, err := jsonx.Marshal(newContentItem(e, "post", "https://example.com/hello/", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"Secret", "Open.", "content", "body", "access", "page_doc"} {
		if strings.Contains(string(b), bad) {
			t.Errorf("public JSON contains %q: %s", bad, b)
		}
	}
}
