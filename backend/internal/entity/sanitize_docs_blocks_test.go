package entity

import (
	"encoding/json/jsontext"
	"os"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/testutil"
)

// docs-blocks.html is the exact output of the docs-publish converter for the
// steps, tabs and details blocks. docs-publish reads the same file, so the
// markup the publisher writes and the policy that keeps it cannot drift.
func TestRichTextKeepsDocsBlocks(t *testing.T) {
	html, err := os.ReadFile("testdata/docs-blocks.html")
	testutil.RequireNoError(t, err)
	raw, err := jsonx.Marshal(map[string]string{"content": string(html)})
	testutil.RequireNoError(t, err)

	out, err := SanitizeAttributesAgainst(jsontext.Value(raw), nil)
	testutil.RequireNoError(t, err)
	testutil.Equal(t, string(raw), string(out))
}

func TestRichTextDetailsAttributes(t *testing.T) {
	got := richText().Sanitize(`<details open class="hm-details" onclick="x()" id="a"><summary class="s">q</summary><p>a</p></details>`)
	testutil.Equal(t, `<details open="" class="hm-details"><summary class="s">q</summary><p>a</p></details>`, got)
}
