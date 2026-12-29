package wpimport

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

// A group, a paragraph and a synced pattern's group coloured with the custom
// picker keep their colours through the import (Convert, then the rich-text
// sanitiser the importer stores bodies with). Their padding is dropped.
func TestImportKeepsPickedBlockColours(t *testing.T) {
	in := `<!-- wp:group {"style":{"color":{"background":"#2f4a3a","text":"#fdf6e3"},"spacing":{"padding":{"top":"32px"}}},"layout":{"type":"constrained"}} -->
<div class="wp-block-group has-text-color has-background" style="color:#fdf6e3;background-color:#2f4a3a;padding-top:32px"><!-- wp:paragraph -->
<p>Rye, a fruit loaf and a jar of marmalade.</p>
<!-- /wp:paragraph --></div>
<!-- /wp:group -->

<!-- wp:paragraph {"style":{"color":{"background":"#d9a441"}}} -->
<p class="has-background" style="background-color:#d9a441">Order by Wednesday noon.</p>
<!-- /wp:paragraph -->`
	for _, raw := range []bool{false, true} {
		out := entity.SanitizeRichText(Convert(in, raw).HTML)
		for _, want := range []string{
			`class="wp-block-group has-text-color has-background`,
			`style="color: #fdf6e3; background-color: #2f4a3a"`,
			`<p class="has-background" style="background-color: #d9a441">Order by Wednesday noon.</p>`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("raw=%v: lacks %s\n%s", raw, want, out)
			}
		}
		if strings.Contains(out, "padding") {
			t.Errorf("raw=%v: padding kept\n%s", raw, out)
		}
	}
}
