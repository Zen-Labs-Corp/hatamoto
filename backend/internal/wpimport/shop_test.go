package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// The WooCommerce pages are found by their shortcode or block, as typed or as
// WordPress renders them; ordinary pages are not.
func TestShopRoleOf(t *testing.T) {
	for name, tc := range map[string]struct {
		it   Item
		want string
	}{
		"cart block, raw":          {Item{Raw: "<!-- wp:paragraph --><p>Free fitting.</p><!-- /wp:paragraph -->\n<!-- wp:woocommerce/cart -->\n<div class=\"wp-block-woocommerce-cart\"><!-- wp:woocommerce/checkout-fields-block /--></div>"}, shopRoleCart},
		"checkout block, rendered": {Item{Content: `<div data-block-name="woocommerce/checkout" class="wp-block-woocommerce-checkout alignwide">`}, shopRoleCheckout},
		"cart shortcode":           {Item{Content: "<p>[woocommerce_cart]</p>"}, shopRoleCart},
		"account shortcode":        {Item{Raw: "<!-- wp:shortcode -->[woocommerce_my_account]<!-- /wp:shortcode -->"}, shopRoleAccount},
		"order tracking":           {Item{Raw: "[woocommerce_order_tracking]"}, shopRoleTracking},
		"classic shortcode block":  {Item{Raw: `<!-- wp:woocommerce/classic-shortcode {"shortcode":"checkout"} /-->`}, shopRoleCheckout},
		"classic cart, rendered":   {Item{Content: `<div class="woocommerce"><form class="woocommerce-cart-form" action="/cart/">`}, shopRoleCart},
		"empty WooCommerce box (any shop shortcode over REST)": {Item{Content: `<div class="woocommerce"></div>`}, ""},
		"ordinary page": {Item{Content: "<p>Buy a bike in the shop.</p>", Raw: "<p>Buy a bike in the shop.</p>"}, ""},
	} {
		if got := shopRoleOf(&tc.it); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// shopDump is a WooCommerce site as the REST source reads it.
func shopDump() *Dump {
	return &Dump{Site: Site{URL: "https://shop.example"},
		Detect: Detection{Namespaces: []string{"wp/v2", "wc/v3", "wc/store/v1"},
			CustomTypes: []CustomType{{Slug: "product", Name: "Products", RESTBase: "product", HasArchive: true, ArchiveSlug: "shop"}}},
		Items: []Item{
			{ID: "35", Type: "page", Status: wpPublish, Slug: "shop", Title: "Shop", Link: "https://shop.example/shop/"},
			{ID: "36", Type: "page", Status: wpPublish, Slug: "cart", Title: "Cart", Link: "https://shop.example/cart/",
				Content: `<p>Free fitting.</p><div data-block-name="woocommerce/cart" class="wp-block-woocommerce-cart"><button>Add to cart</button></div>`},
			{ID: "37", Type: "page", Status: wpPublish, Slug: "checkout", Title: "Checkout", Link: "https://shop.example/checkout/", Content: `<div data-block-name="woocommerce/checkout"></div>`},
			{ID: "38", Type: "page", Status: wpPublish, Slug: "my-account", Title: "My account", Link: "https://shop.example/my-account/", Content: `<div class="woocommerce"></div>`},
			{ID: "13", Type: "page", Status: wpPublish, Slug: "about", Title: "About", Link: "https://shop.example/about/", Content: "<p>About us.</p>"},
			{ID: "40", Type: "product", Status: wpPublish, Slug: "road-105", Title: "Road 105", Link: "https://shop.example/product/road-105/", Content: "<p>Aluminium frame.</p>"},
			{ID: "41", Type: "product", Status: wpPublish, Slug: "sealant", Title: "Sealant", Link: "https://shop.example/product/sealant/", Content: "<p>Seals.</p>"},
		}}
}

// The scan of a WooCommerce site said "100% import without changes" and named
// no shop. It now says plainly that shop functions do not come across, counts
// the products as small losses, says which pages are left out and lists the
// shop page, which becomes a draft.
func TestScanSaysShopFunctionsDoNotComeAcross(t *testing.T) {
	d := shopDump()
	markShop(d, nil)
	leaveOutByDefault(d)
	roles := map[string]string{}
	for _, it := range append(slices.Clone(d.Items), d.WooPages...) {
		roles[it.Slug] = it.ShopRole
	}
	if want := map[string]string{"shop": shopRoleShop, "cart": shopRoleCart, "checkout": shopRoleCheckout, "my-account": shopRoleAccount, "about": "", "road-105": "", "sealant": ""}; fmt.Sprint(roles) != fmt.Sprint(want) {
		t.Errorf("roles %v, want %v", roles, want)
	}
	rep := Scan(d, "test")
	for _, want := range []string{"WooCommerce: shop functions do not come across, as Hatamoto has no shop.", "2 products come across as pages", "without prices or an Add to cart button.",
		"The cart, checkout and My account pages are left out.", "The shop page is imported as a draft."} {
		if !strings.Contains(rep.Shop, want) {
			t.Errorf("shop line %q lacks %q", rep.Shop, want)
		}
	}
	if rep.Fidelity.Percent == 100 || rep.Fidelity.High != 1 || rep.Fidelity.Medium != 3 {
		t.Errorf("fidelity %+v, want 1 without changes and 3 small losses", rep.Fidelity)
	}
	var reviewed []string
	for _, n := range rep.LowFidelity {
		reviewed = append(reviewed, n.Title+": "+n.Reason)
	}
	for _, want := range []string{"Shop: WooCommerce shop page: imported as a draft; /shop lists the products instead"} {
		if !slices.Contains(reviewed, want) {
			t.Errorf("pages to review %q lack %q", reviewed, want)
		}
	}
	if len(reviewed) != 1 {
		t.Errorf("pages to review %q: want the shop page, not every product", reviewed)
	}
	if slices.Contains(rep.UnsupportedPlugins, "WooCommerce") {
		t.Errorf("WooCommerce is still listed as a plugin that is not imported: %v", rep.UnsupportedPlugins)
	}
	if !strings.Contains(rep.Summary(), "Shop: WooCommerce: shop functions do not come across") {
		t.Errorf("the CLI summary lacks the shop line:\n%s", rep.Summary())
	}
	for _, it := range d.Items {
		if got := itemStatus(&it); (it.ShopRole != "") != (got == "draft") {
			t.Errorf("%s: status %s", it.Slug, got)
		}
	}
	if plain := Scan(&Dump{Items: []Item{{ID: "1", Type: "page", Status: wpPublish, Content: "<p>x</p>"}}}, "test"); plain.Shop != "" {
		t.Errorf("a site without a shop got %q", plain.Shop)
	}
}

// With the application password the WooCommerce settings name the pages, so a
// cart page whose body says nothing is still found, and the product archive
// address WordPress names ("shop") becomes the products' archive.
func TestRESTReadsShopPagesFromSettings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := r.URL.Query().Get("rest_route")
		if route == "" {
			route = strings.TrimPrefix(r.URL.Path, "/wp-json")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		switch route {
		case "/", "":
			fmt.Fprint(w, `{"name":"Shop","url":"http://x","namespaces":["wp/v2","wc/v3"],"authentication":{"application-passwords":{}}}`)
		case "/wp/v2/users/me":
			fmt.Fprint(w, `{"id":1}`)
		case "/wp/v2/types":
			fmt.Fprint(w, `{"page":{"slug":"page","name":"Pages","rest_base":"pages","has_archive":false},"product":{"slug":"product","name":"Products","rest_base":"product","has_archive":"shop"}}`)
		case "/wp/v2/pages":
			fmt.Fprint(w, `[{"id":5,"slug":"basket","status":"publish","link":"http://x/basket/","title":{"rendered":"Basket"},"content":{"rendered":"<p>Your basket.</p>","raw":"<p>Your basket.</p>"}},`+
				`{"id":6,"slug":"shop","status":"publish","link":"http://x/shop/","title":{"rendered":"Shop"},"content":{"rendered":"","raw":""}},`+
				`{"id":7,"slug":"about","status":"publish","link":"http://x/about/","title":{"rendered":"About"},"content":{"rendered":"<p>a</p>","raw":"<p>a</p>"}}]`)
		case "/wp/v2/product":
			fmt.Fprint(w, `[{"id":9,"slug":"bike","status":"publish","link":"http://x/product/bike/","title":{"rendered":"Bike"},"content":{"rendered":"<p>b</p>"}}]`)
		case "/wc/v3/settings/products":
			fmt.Fprint(w, `[{"id":"woocommerce_shop_page_id","value":"6"}]`)
		case "/wc/v3/settings/advanced":
			fmt.Fprint(w, `[{"id":"woocommerce_cart_page_id","value":"5"},{"id":"woocommerce_checkout_page_id","value":""},{"id":"woocommerce_terms_page_id","value":"7"}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, User: "owner", AppPassword: "abcd efgh", AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]string{}
	for _, it := range append(slices.Clone(d.Items), d.WooPages...) {
		roles[it.Slug] = it.ShopRole
	}
	if len(d.WooPages) != 1 || d.WooPages[0].Slug != "basket" {
		t.Errorf("left out %v, want the cart page with a slug of its own", d.WooPages)
	}
	if roles["basket"] != shopRoleCart || roles["shop"] != shopRoleShop || roles["about"] != "" || roles["bike"] != "" {
		t.Errorf("roles %v", roles)
	}
	if d.Detect.Shop != "WooCommerce" {
		t.Errorf("shop %q", d.Detect.Shop)
	}
	if ct := d.Detect.CustomTypes; len(ct) != 1 || ct[0].ArchiveSlug != "shop" || !ct[0].HasArchive {
		t.Errorf("product type %+v, want its archive at /shop", ct)
	}
}

// From an export file WooCommerce's bookkeeping taxonomies became public
// archives (/product_type/simple/ answered 200), and product_visibility, too
// long for a kind, gave one warning per term.
func TestWXRSkipsWooCommerceBookkeepingTaxonomies(t *testing.T) {
	const wxr = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:wp="http://wordpress.org/export/1.2/" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/">
<channel><title>Shop</title><link>https://old.example</link><wp:base_site_url>https://old.example</wp:base_site_url><wp:base_blog_url>https://old.example</wp:base_blog_url>
<wp:term><wp:term_id>5</wp:term_id><wp:term_taxonomy>product_type</wp:term_taxonomy><wp:term_slug>simple</wp:term_slug><wp:term_name><![CDATA[simple]]></wp:term_name></wp:term>
<wp:term><wp:term_id>6</wp:term_id><wp:term_taxonomy>product_visibility</wp:term_taxonomy><wp:term_slug>featured</wp:term_slug><wp:term_name><![CDATA[featured]]></wp:term_name></wp:term>
<wp:term><wp:term_id>7</wp:term_id><wp:term_taxonomy>product_cat</wp:term_taxonomy><wp:term_slug>bikes</wp:term_slug><wp:term_name><![CDATA[Bikes]]></wp:term_name></wp:term>
<item><title>Road 105</title><link>https://old.example/product/road-105/</link><dc:creator>owner</dc:creator><content:encoded><![CDATA[<p>Frame.</p>]]></content:encoded>
<wp:post_id>40</wp:post_id><wp:post_name>road-105</wp:post_name><wp:status>publish</wp:status><wp:post_type>product</wp:post_type>
<category domain="product_type" nicename="simple"><![CDATA[simple]]></category><category domain="product_visibility" nicename="featured"><![CDATA[featured]]></category><category domain="product_cat" nicename="bikes"><![CDATA[Bikes]]></category></item>
<item><title>Cart</title><link>https://old.example/cart/</link><dc:creator>owner</dc:creator><content:encoded><![CDATA[<!-- wp:woocommerce/cart --><div class="wp-block-woocommerce-cart"></div><!-- /wp:woocommerce/cart -->]]></content:encoded>
<wp:post_id>36</wp:post_id><wp:post_name>cart</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
</channel></rss>`
	d, err := ParseWXR(strings.NewReader(wxr), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range d.Terms {
		if term.Taxonomy != "product_cat" {
			t.Errorf("term of %s imported", term.Taxonomy)
		}
	}
	Selection{WooPages: true}.Apply(d)
	for _, it := range d.Items {
		for _, ref := range it.Terms {
			if ref.Taxonomy != "product_cat" {
				t.Errorf("%s keeps a %s term", it.Slug, ref.Taxonomy)
			}
		}
		if it.Slug == "cart" && it.ShopRole != shopRoleCart {
			t.Errorf("the cart page of an export file is not found: %q", it.ShopRole)
		}
	}
	if d.Detect.Shop != "WooCommerce" {
		t.Errorf("shop %q", d.Detect.Shop)
	}
	a := &AuditResult{Failures: []AuditFailure{{URL: "/cart/", Status: 404, Reason: "answers 404"}}}
	a.explainShopPages(shopPaths(d))
	if got := a.Failures[0].Reason; got != "WooCommerce cart page: imported as a draft, Hatamoto has no shop" {
		t.Errorf("audit reason %q", got)
	}
}

// A menu item for a WooCommerce page that is left out would be a dead link:
// it is left out too, with a warning. Other items stay.
func TestMenuLeavesOutItemsOfLeftOutShopPages(t *testing.T) {
	d := shopDump()
	markShop(d, nil)
	leaveOutByDefault(d)
	r := &Runner{dump: d, res: &Result{}, infos: map[string]*entInfo{}, hosts: map[string]bool{"shop.example": true}}
	if ri, ok := r.menuItem(context.Background(), MenuItem{ID: "1", Type: "post_type", ObjectID: "36", URL: "https://shop.example/cart/"}); ok {
		t.Errorf("menu item for the cart page kept: %+v", ri)
	}
	if got := strings.Join(r.res.Warnings, "\n"); got != `menu item "Cart" left out: it links a WooCommerce page that is not imported` {
		t.Errorf("warnings %q", got)
	}
	if _, ok := r.menuItem(context.Background(), MenuItem{ID: "2", Title: "Blog", Type: "custom", URL: "https://shop.example/blog/"}); !ok {
		t.Error("an ordinary menu item was left out")
	}
}
