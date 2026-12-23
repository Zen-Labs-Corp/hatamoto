package wpimport

import (
	"fmt"
	"strings"
	"testing"
)

// An Elementor image set to a size smaller than its column shows at that size
// in WordPress (a 300 pixel medium picture in a 380 pixel column), centred
// unless aligned. It filled the column.
func TestElementorImageKeepsItsSize(t *testing.T) {
	cases := []struct {
		name, settings string
		maxw, as       string // maxw: the width cap the image gets (its w style)
	}{
		{"medium, centred by default", `"image_size":"medium"`, "300px", "center"},
		{"thumbnail on the left", `"image_size":"thumbnail","align":"left"`, "150px", ""},
		{"large on the right", `"image_size":"large","align":"right"`, "1024px", "end"},
		{"custom size", `"image_size":"custom","image_custom_dimension":{"width":"420","height":"280"}`, "420px", "center"},
		{"full size", `"image_size":"full"`, "", ""},
		{"no size saved", `"align":"center"`, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := `[{"id":"s1","elType":"section","settings":{},"elements":[{"id":"c1","elType":"column","settings":{"_column_size":100},"elements":[` +
				`{"id":"w1","elType":"widget","widgetType":"image","settings":{"image":{"url":"https://cdn.example.test/cakes.jpg","id":9},` + c.settings + `},"elements":[]}]}]}]`
			res := elTestLayout(t, doc, layoutEnv{})
			imgs := elTestFind(res, "image")
			if len(imgs) != 1 {
				t.Fatalf("images: %v", elTestKinds(res))
			}
			base := imgs[0].S["base"]
			if base["w"] != c.maxw || base["as"] != c.as {
				t.Errorf("style %v, want w %q as %q", imgs[0].S, c.maxw, c.as)
			}
			// A max-width would replace the image's max-width:100%: a Large
			// picture then ran past its column and off a phone's screen.
			if base["maxw"] != "" {
				t.Errorf("style %v sets max-width", imgs[0].S)
			}
		})
	}
}

// Over the site's address the picture's class names its size and its width
// attribute the width WordPress drew it at; the page stylesheet its alignment.
func TestElementorRenderedImageKeepsItsSize(t *testing.T) {
	img := func(id, class string, w int) string {
		return `<div class="elementor-element elementor-element-` + id + ` elementor-widget elementor-widget-image" data-id="` + id + `" data-element_type="widget" data-widget_type="image.default"><div class="elementor-widget-container">` +
			fmt.Sprintf(`<img width="%d" height="200" src="https://cdn.example.test/cakes-300x200.jpg" class="attachment-%s size-%s wp-image-9" alt="Cakes">`, w, class, class) + `</div></div>`
	}
	html := `<div class="elementor elementor-73"><section class="elementor-section elementor-top-section elementor-element elementor-element-5ec7101" data-id="5ec7101" data-element_type="section"><div class="elementor-container"><div class="elementor-column elementor-col-100 elementor-top-column elementor-element elementor-element-c1a2b3c" data-id="c1a2b3c" data-element_type="column"><div class="elementor-widget-wrap">` +
		img("a1a1a1a", "medium", 300) + img("b2b2b2b", "thumbnail", 150) + img("c3c3c3c", "full", 1200) + `</div></div></div></section></div>`
	els, err := elementorFromHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	applyElementorCSS(els, `.elementor-73 .elementor-element.elementor-element-b2b2b2b{text-align:left;}`)
	res := elTestMap(t, els, layoutEnv{})
	want := map[string][2]string{"el-a1a1a1a": {"300px", "center"}, "el-b2b2b2b": {"150px", ""}, "el-c3c3c3c": {"", ""}}
	for _, n := range elTestFind(res, "image") {
		w, ok := want[n.ID]
		if !ok {
			t.Fatalf("unexpected image %s", n.ID)
		}
		if n.S["base"]["w"] != w[0] || n.S["base"]["as"] != w[1] || n.S["base"]["maxw"] != "" {
			t.Errorf("%s style %v, want w %q as %q", n.ID, n.S, w[0], w[1])
		}
		delete(want, n.ID)
	}
	if len(want) != 0 {
		t.Errorf("images missing: %v", want)
	}
}

// In a row of containers' children align-self is vertical: a sized image there
// keeps its width and loses the centring.
func TestElementorSizedImageInARow(t *testing.T) {
	const img = `{"id":"%","elType":"widget","widgetType":"image","settings":{"image":{"url":"https://cdn.example.test/%.png"},"image_size":"medium"},"elements":[]}`
	res := elTestLayout(t, `[{"id":"r1","elType":"container","settings":{"content_width":"full","flex_direction":"row"},"elements":[`+strings.ReplaceAll(img, "%", "a")+`,`+strings.ReplaceAll(img, "%", "b")+`]}]`, layoutEnv{})
	for _, n := range elTestFind(res, "image") {
		if n.S["base"]["w"] != "300px" || n.S["base"]["as"] != "" || n.S["base"]["minw"] != "0" {
			t.Errorf("image in a row: %v", n.S)
		}
	}
}
