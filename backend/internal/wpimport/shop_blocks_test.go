package wpimport

import (
	"os"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

// The files in testdata/shop are what WooCommerce 10 renders for its product
// blocks and shortcodes, as the REST API hands them over.
func TestConvertTakesPricesAndButtonsOutOfProductCards(t *testing.T) {
	const site = "https://shop.example.test/product/"
	for _, tc := range []struct {
		file       string
		keep, gone []string
	}{
		{"product-new", []string{`href="` + site + `reed-diffuser/"`, "Reed diffuser", "diffuser-324x324.jpg", "Harbour gift box"}, nil},
		{"products-shortcode", []string{`href="` + site + `beeswax-pillar/"`, "Beeswax pillar", "pillar-set-324x324.jpg"}, nil},
		{"product-collection", []string{`href="` + site + `beeswax-pillar/"`, "Beeswax pillar", "pillar-set-1024x731.jpg"}, []string{"Dismiss", "View cart"}},
		{"single-product", []string{"Harbour gift box", "gift-boxes", "A best seller from our workshop."}, []string{"12 in stock"}},
		{"featured-product", []string{"Shop now", `href="/shop/"`, "gift-boxes"}, nil},
		{"product-page-shortcode", []string{"Harbour gift box", "A best seller from our workshop.", "Burns for about 40 hours.", "Related products", "Reed diffuser", "SKU:"},
			[]string{"12 in stock", "Reviews", "Your review", "There are no reviews yet"}},
		{"add-to-cart-shortcode", nil, nil},
	} {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := os.ReadFile("testdata/shop/" + tc.file + ".html")
			if err != nil {
				t.Fatal(err)
			}
			c := Convert("<p>Before</p>"+string(raw)+"<p>After</p>", false)
			out := entity.SanitizeRichText(c.HTML)
			// A featured product shows no price unless its owner adds the block.
			if c.ShopParts != (tc.file != "featured-product") {
				t.Errorf("ShopParts = %v", c.ShopParts)
			}
			for _, w := range append(tc.keep, "<p>Before</p>", "<p>After</p>") {
				if !strings.Contains(out, w) {
					t.Errorf("lost %q in %s", w, out)
				}
			}
			for _, w := range append(tc.gone, "$", "&#36;", "Add to cart", "add-to-cart", "quantity", "Quantity") {
				if strings.Contains(out, w) {
					t.Errorf("left %q in %s", w, out)
				}
			}
			if tc.file == "add-to-cart-shortcode" && strings.ReplaceAll(out, "\n", "") != "<p>Before</p><p>After</p>" {
				t.Errorf("an empty wrapper stayed: %s", out)
			}
			if len(c.Forms) > 0 {
				t.Errorf("a shop form is reported as a lost form: %v", c.Forms)
			}
			if again := Convert(c.HTML, false); again.HTML != c.HTML {
				t.Errorf("not stable:\n%s\n%s", c.HTML, again.HTML)
			}
		})
	}
}

func TestConvertKeepsPricesTheOwnerWrote(t *testing.T) {
	for _, in := range []string{
		`<p>A tin is $18.00, two for $30. <a href="https://shop.example.test/product/tin/?add-to-cart=5">Add to cart</a></p>`,
		`<table class="price"><tbody><tr><td class="quantity">2</td><td class="price">$30</td></tr></tbody></table>`,
		`<div class="price-list"><p class="price">From $18</p><p class="stock">In stock</p></div>`,
		`<p>Prices <span class="onsale">now lower</span></p>`,
	} {
		if c := Convert(in, false); c.ShopParts || c.HTML != in {
			t.Errorf("changed %s\n   to %s", in, c.HTML)
		}
	}
	// A price typed into a paragraph next to the products of a WooCommerce block.
	in := `<div class="wp-block-woocommerce-product-collection"><p>From $18</p><ul class="wc-block-product-template"><li class="wc-block-product"><a href="/product/tin/">Tin</a><div class="wc-block-components-product-price">$18</div></li></ul></div>`
	if c := Convert(in, false); !strings.Contains(c.HTML, "<p>From $18</p>") || strings.Contains(c.HTML, ">$18<") {
		t.Errorf("got %s", c.HTML)
	}
}

// A link that still leads somewhere stays: "Read more" of a product that is
// sold out, and the shop of an external product.
func TestConvertKeepsProductLinksThatWork(t *testing.T) {
	in := `<ul class="products"><li class="product type-product"><a href="/product/tin/">Tin</a><a href="/product/tin/" class="button product_type_simple">Read more</a></li>` +
		`<li class="product type-product"><a href="/product/book/">Book</a><a href="https://books.example.test/1" class="button product_type_external">Buy at the publisher</a><span class="price">$9</span></li>` +
		`<li class="product type-product"><a href="/product/box/">Box</a><a href="/product/box/" class="button product_type_variable add_to_cart_button">Select options</a></li></ul>`
	c := Convert(in, false)
	for _, w := range []string{"Read more", "Buy at the publisher", ">Box<"} {
		if !strings.Contains(c.HTML, w) {
			t.Errorf("lost %q in %s", w, c.HTML)
		}
	}
	if strings.Contains(c.HTML, "Select options") || strings.Contains(c.HTML, "$9") {
		t.Errorf("got %s", c.HTML)
	}
}

func TestScanListsPagesWithProductCards(t *testing.T) {
	raw, err := os.ReadFile("testdata/shop/product-new.html")
	if err != nil {
		t.Fatal(err)
	}
	d := &Dump{Items: []Item{
		{ID: "1", Type: "page", Title: "Home", Status: wpPublish, Content: string(raw)},
		{ID: "2", Type: "page", Title: "Prices", Status: wpPublish, Content: "<p>A tin is $18.</p>"},
	}}
	rep := Scan(d, "rest")
	if len(rep.LowFidelity) != 1 || rep.LowFidelity[0].ID != "1" || !slices.Contains(strings.Split(rep.LowFidelity[0].Reason, "; "), shopPartsReason) {
		t.Errorf("notes = %+v", rep.LowFidelity)
	}
}
