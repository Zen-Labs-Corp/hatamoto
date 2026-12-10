package entity

import (
	"encoding/json/jsontext"
	"os"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/testutil"
)

var docsBlocksFixtures = []string{"testdata/docs-blocks.html", "testdata/docs-blocks-nested.html"}

// The fixtures are the exact output of the docs-publish converter for the
// steps, tabs and details blocks (docs-blocks-nested.html: details inside a tabs
// panel and a steps item). docs-publish reads the same files, so the markup the
// publisher writes and the policy that keeps it cannot drift.
func TestRichTextKeepsDocsBlocks(t *testing.T) {
	for _, f := range docsBlocksFixtures {
		t.Run(f, func(t *testing.T) {
			html, err := os.ReadFile(f)
			testutil.RequireNoError(t, err)
			raw, err := jsonx.Marshal(map[string]string{"content": string(html)})
			testutil.RequireNoError(t, err)

			out, err := SanitizeAttributesAgainst(jsontext.Value(raw), nil)
			testutil.RequireNoError(t, err)
			testutil.Equal(t, string(raw), string(out))
		})
	}
}

// The policy is a fixed point on the docs blocks markup: sanitising its own
// output changes nothing.
func TestRichTextDocsBlocksIdempotent(t *testing.T) {
	inputs := map[string]string{
		"details in details": `<details class="hm-details"><summary>a</summary><details open class="hm-details"><summary>b</summary><p>c</p></details></details>`,
	}
	for _, f := range docsBlocksFixtures {
		b, err := os.ReadFile(f)
		testutil.RequireNoError(t, err)
		inputs[f] = string(b)
	}
	for name, in := range inputs {
		t.Run(name, func(t *testing.T) {
			once := richText().Sanitize(in)
			testutil.Equal(t, once, richText().Sanitize(once))
		})
	}
}

func TestRichTextDetailsAttributes(t *testing.T) {
	got := richText().Sanitize(`<details open class="hm-details" onclick="x()" id="a"><summary class="s">q</summary><p>a</p></details>`)
	testutil.Equal(t, `<details open="" class="hm-details"><summary class="s">q</summary><p>a</p></details>`, got)
}
