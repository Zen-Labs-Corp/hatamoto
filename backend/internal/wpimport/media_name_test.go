package wpimport

import "testing"

func TestNameForBytes(t *testing.T) {
	for _, c := range []struct{ name, sniffed, want string }{
		{"photo.jpg", "image/webp", "photo.webp"},
		{"photo.JPG", "image/webp", "photo.webp"},
		{"logo.png", "image/avif", "logo.avif"},
		{"photo.webp", "image/jpeg", "photo.jpg"},
		{"photo.jpg", "image/jpeg", "photo.jpg"},        // matches already
		{"photo.jpeg", "image/jpeg", "photo.jpeg"},      // matches already
		{"page.jpg", "text/html", "page.jpg"},           // not an image: refused later, name kept
		{"drawing.jpg", "image/svg+xml", "drawing.jpg"}, // svg pairs only with itself
		{"doc.pdf", "image/webp", "doc.pdf"},            // not an image name
		{"noext", "image/webp", "noext"},
	} {
		if got := nameForBytes(c.name, c.sniffed); got != c.want {
			t.Errorf("nameForBytes(%q, %q) = %q, want %q", c.name, c.sniffed, got, c.want)
		}
	}
}
