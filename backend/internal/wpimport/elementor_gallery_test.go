package wpimport

import (
	"strings"
	"testing"
)

// The names Elementor itself stores: wp_gallery in the Basic Gallery, link in a
// box, caption in a picture.
func TestElementorGalleryAndLinks(t *testing.T) {
	const pics = `[{"id":1,"url":"https://old.example/a.jpg"},{"id":2,"url":"https://old.example/b.jpg"}]`
	one := func(typ, set string) layoutResult {
		return elTestLayout(t, `[{"id":"a1","elType":"widget","widgetType":"`+typ+`","settings":`+set+`,"elements":[]},
			{"id":"a2","elType":"widget","widgetType":"heading","settings":{"title":"Next"},"elements":[]}]`, layoutEnv{})
	}
	if n := len(elTestFind(one("image-gallery", `{"wp_gallery":`+pics+`,"gallery_columns":"3"}`), "image")); n != 2 {
		t.Errorf("basic gallery: %d pictures, want 2", n)
	}
	if res := one("image-gallery", `{"gallery_columns":"3"}`); res.Mapped != 1 {
		t.Errorf("a gallery without pictures counts as mapped: %d", res.Mapped)
	}
	for typ, set := range map[string]string{
		"icon-box":  `{"title_text":"Call us & ask","description_text":"Daily","link":{"url":"tel:+6135550100"}}`,
		"image-box": `{"title_text":"Call us & ask","image":{"url":"https://old.example/a.jpg"},"link":{"url":"tel:+6135550100"}}`,
	} {
		res := one(typ, set)
		if h := elTestFind(res, "heading"); len(h) != 2 || h[0].P["html"] != `<a href="tel:+6135550100">Call us &amp; ask</a>` {
			t.Errorf("%s: title without its link: %s", typ, mustJSON(t, res.Doc.Nodes))
		}
		if img := elTestFind(res, "image"); typ == "image-box" && (len(img) != 1 || img[0].P["href"] != "tel:+6135550100") {
			t.Errorf("%s: picture without its link: %s", typ, mustJSON(t, res.Doc.Nodes))
		}
	}
	res := one("image", `{"image":{"url":"https://old.example/a.jpg"},"caption_source":"custom","caption":"Our <em>paddle</em>"}`)
	if img := elTestFind(res, "image"); len(img) != 1 || img[0].P["caption"] != "Our paddle" {
		t.Errorf("caption: %s", mustJSON(t, res.Doc.Nodes))
	}
	long := strings.Repeat("x", elMaxHeading)
	if h := elTestFind(one("icon-box", `{"title_text":"`+long+`","link":{"url":"tel:1"}}`), "heading"); len(h) != 2 || h[0].P["text"] != long {
		t.Error("a title too long for a link lost its text")
	}
}
