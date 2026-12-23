package wpimport

import (
	"fmt"
	"slices"
	"strings"
)

// defaultOffTypes are plugin post types that hold a plugin's own content
// (flip books and the like) rather than pages of the site. The scan lists them
// but they are not imported unless chosen (see formPluginType for types never
// offered).
var defaultOffTypes = map[string]bool{"3d-flip-book": true}

// DefaultOffType reports whether a post type is offered unchecked and left out
// when the import names no types.
func DefaultOffType(slug string) bool { return defaultOffTypes[slug] }

var wooPageSlugs = map[string]bool{"cart": true, "checkout": true, "my-account": true}

var wooPageMarkers = []string{
	"[woocommerce_cart", "[woocommerce_checkout", "[woocommerce_my_account",
	"wp:woocommerce/cart", "wp:woocommerce/checkout",
	"wp-block-woocommerce-cart", "wp-block-woocommerce-checkout",
	"woocommerce-cart-form", "woocommerce-MyAccount",
}

func wooMarked(it Item) bool {
	for _, m := range wooPageMarkers {
		if strings.Contains(it.Content, m) || strings.Contains(it.Raw, m) {
			return true
		}
	}
	return false
}

// wooSite reports whether the source runs WooCommerce: a REST namespace of it,
// or a page carrying one of its markers (the only signal in an export file).
func wooSite(d *Dump) bool {
	for _, ns := range d.Detect.Namespaces {
		if n, _ := namespacePlugin(ns); n == "WooCommerce" {
			return true
		}
	}
	return slices.ContainsFunc(d.Items, func(it Item) bool { return it.Type == "page" && wooMarked(it) })
}

// leaveOutByDefault sets aside the WooCommerce cart, checkout and account pages
// (restored by Selection.WooPages) and names the plugin types left out unless
// chosen. Call it once OldURLs are known: the set-aside pages leave OldURLs too,
// so the audit does not ask for pages the report says were left out.
func leaveOutByDefault(d *Dump) {
	site := wooSite(d)
	var titles []string
	gone := map[string]bool{}
	items := d.Items[:0]
	for _, it := range d.Items {
		if it.Type == "page" && (wooMarked(it) || site && wooPageSlugs[it.Slug]) {
			d.WooPages = append(d.WooPages, it)
			titles = append(titles, it.Title)
			if it.Link != "" {
				gone[normPath(pathOf(it.Link))] = true
			}
			continue
		}
		items = append(items, it)
	}
	d.Items = items
	if len(titles) > 0 {
		d.OldURLs = slices.DeleteFunc(d.OldURLs, func(u string) bool { return gone[normPath(pathOf(u))] })
		d.Warnings = append(d.Warnings, fmt.Sprintf("%s not imported: the shop's cart, checkout and account pages are left out by default (%s)",
			plural(len(titles), "WooCommerce page", "WooCommerce pages"), strings.Join(titles, ", ")))
	}
	count := map[string]int{}
	for _, it := range d.Items {
		if defaultOffTypes[it.Type] {
			count[it.Type]++
		}
	}
	for _, t := range sortedKeys(count) {
		d.Warnings = append(d.Warnings, fmt.Sprintf("%d %s items not imported unless chosen in the import options: plugin content, not pages", count[t], t))
	}
}
