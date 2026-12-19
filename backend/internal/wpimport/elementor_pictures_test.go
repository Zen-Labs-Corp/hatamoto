package wpimport

import (
	"strings"
	"testing"
)

// An image carousel and Elementor Pro's gallery lost their pictures: the page
// kept the widget's name as a line of text.
func TestElementorSliderPictures(t *testing.T) {
	const pics = `[{"id":5,"url":"https://cdn.example.test/a.png"},{"id":6,"url":"https://cdn.example.test/b.png"},{"id":7,"url":"https://cdn.example.test/c.png"}]`
	for name, c := range map[string]struct {
		typ, set string
		gtc      map[string]string
		n        int
	}{
		"carousel":       {"image-carousel", `{"carousel_name":"Partner Logos","carousel":` + pics + `,"slides_to_show":"6","slides_to_show_tablet":"3","slides_to_show_mobile":"2"}`, map[string]string{"base": "1fr 1fr 1fr 1fr 1fr 1fr", "md": "1fr 1fr 1fr", "sm": "1fr 1fr"}, 3},
		"carousel as is": {"image-carousel", `{"carousel_name":"Image Carousel","carousel":` + pics + `}`, map[string]string{"base": "1fr 1fr 1fr", "md": "1fr 1fr", "sm": "1fr 1fr"}, 3},
		"slideshow":      {"image-carousel", `{"slides_to_show":"1","carousel":` + pics + `}`, map[string]string{"base": "1fr 1fr 1fr", "md": "1fr 1fr", "sm": "1fr 1fr"}, 3},
		"gallery":        {"gallery", `{"gallery":` + pics + `,"galleries":[{"gallery_title":"New Gallery"}],"show_all_galleries_label":"All","columns":5,"columns_tablet":4,"columns_mobile":3}`, map[string]string{"base": "1fr 1fr 1fr 1fr 1fr", "md": "1fr 1fr 1fr 1fr", "sm": "1fr 1fr 1fr"}, 3},
		"galleries":      {"gallery", `{"gallery_type":"multiple","galleries":[{"gallery_title":"Sheds","multiple_gallery":` + pics + `},{"gallery_title":"Fences","multiple_gallery":` + pics + `}]}`, nil, 6},
	} {
		res := elTestLayout(t, `[{"id":"a1","elType":"widget","widgetType":"`+c.typ+`","settings":`+c.set+`,"elements":[]}]`, layoutEnv{})
		got := mustJSON(t, res.Doc.Nodes)
		if n := len(elTestFind(res, "image")); n != c.n {
			t.Errorf("%s: %d pictures, want %d: %s", name, n, c.n, got)
		}
		for _, bad := range []string{"Partner Logos", "Image Carousel", "New Gallery", "\"All\""} {
			if strings.Contains(got, bad) {
				t.Errorf("%s: %q is shown as text", name, bad)
			}
		}
		g := elTestFind(res, "gallery")
		if len(g) == 0 {
			t.Errorf("%s: no gallery in %v", name, elTestKinds(res))
			continue
		}
		for bp, want := range c.gtc {
			if g[0].S[bp]["gtc"] != want {
				t.Errorf("%s: %s columns = %q, want %q", name, bp, g[0].S[bp]["gtc"], want)
			}
		}
	}
}
