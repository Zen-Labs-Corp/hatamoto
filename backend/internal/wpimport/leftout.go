package wpimport

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// defaultOffTypes are plugin post types that hold a plugin's own content
// (flip books and the like) rather than pages of the site. The scan lists them
// but they are not imported unless chosen (see formPluginType for types never
// offered).
// The venues and organizers of The Events Calendar have no page of their own in
// the free plugin; the text of each event names its place.
var defaultOffTypes = map[string]bool{"3d-flip-book": true, "envira": true, "popup": true, "sp_easy_accordion": true, eventVenueType: true, eventOrganizerType: true, "tec_calendar_embed": true}

// DefaultOffType reports whether a post type is known to be offered unchecked
// and left out when the import names no types. Report.OffTypes has the full
// list of one site.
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

// urlKey compares addresses by path and query, so a plain-permalink page
// (/?page_id=7) does not match the home page or another /?page_id=.
func urlKey(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	return normPath(u.Path) + "?" + u.RawQuery
}

// leaveOutByDefault sets aside the WooCommerce cart, checkout and account pages
// (restored by Selection.WooPages; markShop, run first, finds the ones with
// another slug by the site's own settings) and names the plugin types left out unless
// chosen. Call it once OldURLs are known: the set-aside pages leave OldURLs too,
// so the audit does not ask for pages the report says were left out.
func leaveOutByDefault(d *Dump) {
	site := wooSite(d)
	var titles []string
	items := d.Items[:0]
	for _, it := range d.Items {
		if it.Type == "page" && (wooMarked(it) || site && wooPageSlugs[it.Slug] || shopSystemPage(it.ShopRole)) {
			if it.ShopRole == "" {
				it.ShopRole = shopSlugRole[it.Slug]
			}
			d.WooPages = append(d.WooPages, it)
			titles = append(titles, it.Title)
			continue
		}
		items = append(items, it)
	}
	d.Items = items
	if len(titles) > 0 {
		gone := map[string]bool{}
		for _, l := range publishedLinks(d.WooPages) {
			gone[urlKey(l)] = true
		}
		d.OldURLs = slices.DeleteFunc(d.OldURLs, func(u string) bool { return gone[urlKey(u)] })
		d.Warnings = append(d.Warnings, fmt.Sprintf("%s not imported: the shop's cart, checkout and account pages are left out by default (%s)",
			plural(len(titles), "WooCommerce page", "WooCommerce pages"), strings.Join(titles, ", ")))
	}
	count := map[string]int{}
	for _, it := range d.Items {
		if d.offByDefault(it.Type) && it.Type != eventVenueType && it.Type != eventOrganizerType { // placeEvents names those
			count[it.Type]++
		}
	}
	for _, t := range sortedKeys(count) {
		d.offTypes = append(d.offTypes, t)
		d.Warnings = append(d.Warnings, fmt.Sprintf("%d %s items not imported unless chosen in the import options: plugin content, not pages", count[t], t))
	}
}
