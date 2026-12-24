//go:build integration

package wpimport

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Products inside an Elementor page read over REST: the layout is built from
// the rendered page and must not bring the prices and buttons back.
func TestImportElementorProductCardsOverREST_Integration(t *testing.T) {
	cards, err := os.ReadFile("testdata/shop/products-shortcode.html")
	if err != nil {
		t.Fatal(err)
	}
	e := newACFEnv(t, plainBlogWXR)
	body := elementorFixture(t, "page-rest-sections.html")
	i := strings.Index(body, `<div class="elementor-element elementor-element-w0015`)
	if i < 0 {
		t.Fatal("the fixture has no posts widget")
	}
	widget := `<div class="elementor-element elementor-widget elementor-widget-woocommerce-products" data-id="w0099" data-element_type="widget" data-widget_type="woocommerce-products.default"><div class="elementor-widget-container">` + string(cards) + `</div></div>`
	// The pictures are not under test, and their host does not exist.
	widget = regexp.MustCompile(`<img[^>]*>`).ReplaceAllString(widget, "")
	body = body[:i] + widget + body[i:]
	e.dump = &Dump{Site: e.dump.Site, Items: []Item{{
		ID: "302", Type: "page", Status: "publish", Slug: "rest-shop", Title: "Rest shop",
		Content: strings.ReplaceAll(body, "https://old.example.test", e.srv.URL), Link: e.srv.URL + "/rest-shop/",
	}}}
	res := e.run().res
	attrs := e.attrs("302")
	doc, ok := pageDoc(t, attrs)
	if !ok {
		t.Fatalf("no page_doc: %v", attrs)
	}
	for where, text := range map[string]string{"layout": docText(t, doc), "body": bodyOf(attrs)} {
		if !strings.Contains(text, "Beeswax pillar") {
			t.Errorf("%s lost the product: %s", where, text)
		}
		for _, w := range []string{"24.00", "Add to cart", "add-to-cart"} {
			if strings.Contains(text, w) {
				t.Errorf("%s holds %q", where, w)
			}
		}
	}
	if rep := reportText(res); !strings.Contains(rep, "Elementor*") {
		t.Errorf("report: %s", rep)
	}
}
