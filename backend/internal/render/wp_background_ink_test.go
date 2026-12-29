package render

import (
	"io/fs"
	"strings"
	"testing"
)

// Rich text keeps a block's own background colour (a WordPress group coloured
// with the custom picker), and that colour does not change in dark mode. The
// text on it must not follow the page into dark mode either: a dark-mode token
// would put light text on a light background.
func TestBlockBackgroundTextKeepsLightInk(t *testing.T) {
	css, err := fs.ReadFile(DefaultFS(), "assets/css/wp-compat.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range strings.Split(minifyCSS(string(css)), "}") {
		sel, body, ok := strings.Cut(rule, "{")
		if !ok || strings.TrimSpace(sel) != ".has-background:not(.has-text-color)" {
			continue
		}
		if !strings.Contains(body, "color:#141417") {
			t.Errorf("text on a block background follows the page's dark mode: %s", body)
		}
		return
	}
	t.Fatal("wp-compat.css has no .has-background:not(.has-text-color) rule")
}
