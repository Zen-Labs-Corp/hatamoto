package render

import (
	"os"
	"strings"
	"testing"
)

// A classic [gallery], as an import from a WordPress site's address keeps it
// (div.gallery.gallery-columns-N > figure.gallery-item), had no rules in the
// default theme: its pictures stood one under the other at thumbnail size. It
// is a grid of its columns now, two on a phone, with square thumbnails.
func TestClassicGalleryIsAGrid(t *testing.T) {
	css, err := os.ReadFile("themes/default/assets/css/wp-compat.css")
	if err != nil {
		t.Fatal(err)
	}
	flat := strings.ReplaceAll(string(css), " ", "")
	for _, rule := range []string{
		".hm-entry.gallery{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));",
		".hm-entry.gallery-columns-2{grid-template-columns:repeat(2,minmax(0,1fr));}",
		".hm-entry.gallery-size-thumbnail.gallery-iconimg{aspect-ratio:1;object-fit:cover;}",
		".hm-entry.gallery>br{display:none;}",
	} {
		if !strings.Contains(flat, rule) {
			t.Errorf("wp-compat.css lacks %s", rule)
		}
	}
}
