package wpimport

import (
	"slices"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Over REST, a WooCommerce product block or shortcode arrives as the cards it
// showed that day. The picture, the name and the link of a product still work
// here; its price goes stale, and its cart button has nothing behind it. Those
// parts are taken out and the page is listed for review.

// shopPartsReason is the note of an item that lost them.
const shopPartsReason = "WooCommerce products: prices, ratings and Add to cart buttons were taken out, as Hatamoto has no shop (pictures, names and links are kept)"

// shopPartClasses name a part that means nothing without the shop, wherever it stands.
var shopPartClasses = classSet(
	// product blocks
	"wc-block-grid__product-price", "wc-block-grid__product-rating", "wc-block-grid__product-onsale",
	"wc-block-components-product-price", "wc-block-components-product-rating", "wc-block-components-product-sale-badge", "wc-block-components-product-stock-indicator",
	"wp-block-woocommerce-product-price", "wp-block-woocommerce-product-rating", "wp-block-woocommerce-product-sale-badge", "wp-block-woocommerce-product-stock-indicator",
	"wp-block-woocommerce-add-to-cart-form", "wp-block-woocommerce-add-to-cart-with-options", "wc-block-featured-product__price",
	"wc-block-components-notices", "wc-block-components-notice-banner",
	// shortcodes and product pages
	"add_to_cart_inline", "add_to_cart_button", "single_add_to_cart_button", "added_to_cart", "variations_form",
	"woocommerce-notices-wrapper", "woocommerce-product-rating", "woocommerce-Reviews",
)

// shopPartClassesInside are plain words other markup uses too: they count only
// inside a WooCommerce wrapper.
var shopPartClassesInside = classSet("price", "onsale", "star-rating", "quantity", "stock", "wc-tabs", "screen-reader-text",
	"woocommerce-Tabs-panel--reviews", "woocommerce-Price-amount")

// shopWrapperClasses mark markup WooCommerce made; so does the prefix
// "wp-block-woocommerce-".
var shopWrapperClasses = classSet("woocommerce", "wc-block-grid", "wc-block-product", "type-product", "wc-block-featured-product")

func classSet(names ...string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}

func hasClassIn(n *xhtml.Node, set map[string]bool) bool {
	return slices.ContainsFunc(strings.Fields(attr(n, "class")), func(c string) bool { return set[c] })
}

func isShopWrapper(n *xhtml.Node) bool {
	return slices.ContainsFunc(strings.Fields(attr(n, "class")), func(c string) bool {
		return shopWrapperClasses[c] || strings.HasPrefix(c, "wp-block-woocommerce-")
	})
}

// dropShopParts removes the prices, badges, ratings and cart buttons of
// product cards under n and reports whether there were any.
func dropShopParts(n *xhtml.Node, inside bool) bool {
	found := false
	for ch := n.FirstChild; ch != nil; {
		next := ch.NextSibling
		if ch.Type == xhtml.ElementNode {
			in := inside || isShopWrapper(ch)
			switch {
			case isShopPart(ch, in):
				n.RemoveChild(ch)
				found = true
			case dropShopParts(ch, in):
				found = true
				if in && emptyNode(ch) {
					n.RemoveChild(ch)
				}
			}
		}
		ch = next
	}
	return found
}

func isShopPart(n *xhtml.Node, inside bool) bool {
	if hasClassIn(n, shopPartClasses) {
		return true
	}
	if !inside {
		return false
	}
	if hasClassIn(n, shopPartClassesInside) {
		return true
	}
	switch n.DataAtom {
	case atom.Template:
		return true
	case atom.Form:
		return hasClassToken(n, "cart")
	}
	return false
}

// emptyNode reports an element with no text and nothing to see in it.
func emptyNode(n *xhtml.Node) bool {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		switch ch.Type {
		case xhtml.TextNode:
			if strings.TrimSpace(ch.Data) != "" {
				return false
			}
		case xhtml.ElementNode:
			switch ch.DataAtom {
			case atom.Img, atom.Video, atom.Audio, atom.Iframe, atom.Svg, atom.Picture, atom.Hr, atom.Input:
				return false
			}
			if !emptyNode(ch) {
				return false
			}
		}
	}
	return true
}

// withoutShopParts is dropShopParts for a body kept as text (a page builder's).
func withoutShopParts(s string) string {
	if !strings.Contains(s, "woocommerce") && !strings.Contains(s, "wc-block") {
		return s
	}
	root := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Body, Data: "body"}
	nodes, err := xhtml.ParseFragment(strings.NewReader(s), root)
	if err != nil {
		return s
	}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	if !dropShopParts(root, false) {
		return s
	}
	var b strings.Builder
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		_ = xhtml.Render(&b, c)
	}
	return b.String()
}
