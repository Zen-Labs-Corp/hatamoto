package render

import (
	"os"
	"strings"
	"testing"
)

// A <picture> has no box of its own (display:contents), so in a gallery or a
// flex row its <source> elements were items too: every second cell of a
// gallery with WebP copies stayed empty. Browsers do not hide <source>.
func TestPictureSourceTakesNoCell(t *testing.T) {
	const rule = "picture>source{display:none}"
	page := renderDoc(t, nil, nativeDoc(), false)
	if !strings.Contains(page, "picture{display:contents}") || !strings.Contains(page, rule) {
		t.Errorf("the builder css lacks %s", rule)
	}
	css, err := os.ReadFile("themes/default/assets/css/base.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ReplaceAll(strings.ReplaceAll(string(css), " ", ""), ";}", "}"), rule) {
		t.Errorf("base.css lacks %s", rule)
	}
}
