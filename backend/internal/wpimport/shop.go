package wpimport

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
)

// WooCommerce keeps its shop on pages of the site: the shop (the product
// archive), the cart, the checkout, the customer account and order tracking.
// Hatamoto has no shop. The cart, checkout and account pages are left out by
// default (leaveOutByDefault); the shop page and order tracking, and those
// three when Selection.WooPages brings them back, are imported as drafts, so
// nothing broken is public. The scan and the report say that shop functions do
// not come across.

// Shop page roles.
const (
	shopRoleShop     = "shop"
	shopRoleCart     = "cart"
	shopRoleCheckout = "checkout"
	shopRoleAccount  = "myaccount"
	shopRoleTracking = "order_tracking"
)

// shopRoleLabel names a role for the owner.
var shopRoleLabel = map[string]string{
	shopRoleShop: "shop page", shopRoleCart: "cart page", shopRoleCheckout: "checkout page",
	shopRoleAccount: "My account page", shopRoleTracking: "order tracking page",
}

// shopSettingIDs are the WooCommerce settings that hold the id of each page,
// with the settings group the REST API lists them in.
var shopSettingIDs = []struct{ group, id, role string }{
	{"products", "woocommerce_shop_page_id", shopRoleShop},
	{"advanced", "woocommerce_cart_page_id", shopRoleCart},
	{"advanced", "woocommerce_checkout_page_id", shopRoleCheckout},
	{"advanced", "woocommerce_myaccount_page_id", shopRoleAccount},
}

var (
	// shopRawRe finds the shortcode or block of a WooCommerce page in a body
	// as typed (an export file, or the REST edit context).
	shopRawRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`\[woocommerce_(cart|checkout|my_account|order_tracking)[\s\]/]|<!--\s*wp:woocommerce/(cart|checkout)[\s/>-]|<!--\s*wp:woocommerce/classic-shortcode\s*\{[^}]*"shortcode"\s*:\s*"(cart|checkout)"`)
	})
	// shopRenderedRe finds them in a body as WordPress renders it.
	shopRenderedRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`data-block-name="woocommerce/(cart|checkout)"|class="[^"]*\bwp-block-woocommerce-(cart|checkout)\b|class="[^"]*\bwoocommerce-(cart-form|checkout|MyAccount-navigation|form-login|form-track-order)\b`)
	})
)

// shopRoleOf reads the WooCommerce role of a page from its body; "" for none.
func shopRoleOf(it *Item) string {
	norm := func(s string) string {
		switch s {
		case "my_account", "form-login", "MyAccount-navigation":
			return shopRoleAccount
		case "cart-form":
			return shopRoleCart
		case "form-track-order":
			return shopRoleTracking
		}
		return s
	}
	for _, body := range []string{it.Raw, it.Content} {
		if m := shopRawRe().FindStringSubmatch(body); m != nil {
			return norm(firstNonEmpty(m[1:]...))
		}
	}
	if m := shopRenderedRe().FindStringSubmatch(it.Content); m != nil {
		return norm(firstNonEmpty(m[1:]...))
	}
	return ""
}

// shopPageIDs reads the ids of the WooCommerce pages from its settings, which
// the REST API shows to an administrator's application password. It returns
// nil when the site has no WooCommerce or the settings cannot be read; the
// pages are then found by their bodies.
func (s *RESTSource) shopPageIDs(ctx context.Context, d *Dump) map[string]string {
	if !s.c.Authed() || !hasNamespacePrefix(d.Detect.Namespaces, "wc/v3") {
		return nil
	}
	out := map[string]string{}
	groups := map[string][]struct {
		ID    string `json:"id"`
		Value any    `json:"value"`
	}{}
	for _, set := range shopSettingIDs {
		list, read := groups[set.group]
		if !read {
			if _, err := s.c.JSON(ctx, "/wc/v3/settings/"+set.group, url.Values{"_fields": {"id,value"}}, &list); err != nil {
				list = nil
			}
			groups[set.group] = list
		}
		for _, v := range list {
			if v.ID != set.id {
				continue
			}
			if id := fmt.Sprint(v.Value); id != "" && id != "0" && id != "-1" && id != "<nil>" {
				out[id] = set.role
			}
		}
	}
	return out
}

// markShop finds the WooCommerce pages (by the ids its settings name, else by
// their bodies, and the shop page by the product archive's address) and the
// plugin itself.
func markShop(d *Dump, ids map[string]string) {
	woo := hasNamespacePrefix(d.Detect.Namespaces, "wc/") || hasNamespacePrefix(d.Detect.Namespaces, "woocommerce")
	for _, ct := range d.Detect.CustomTypes {
		woo = woo || ct.Slug == "product"
	}
	archive := productArchive(d)
	found := 0
	for i := range d.Items {
		it := &d.Items[i]
		if it.Type != "page" {
			continue
		}
		role := ids[it.ID]
		if role == "" {
			role = shopRoleOf(it)
		}
		if role == "" && archive != "" && it.Link != "" && normPath(underHome(normPath(pathOf(it.Link)), d.Site.HomePath)) == archive {
			role = shopRoleShop // the page WooCommerce shows its products on
		}
		if role != "" {
			it.ShopRole = role
			found++
		}
	}
	if woo || found > 0 {
		d.Detect.Shop = "WooCommerce"
	}
}

// shopNote is the reason a WooCommerce page is listed for review.
func shopNote(it Item, archive string) string {
	label := shopRoleLabel[it.ShopRole]
	if it.ShopRole == shopRoleShop && archive != "" {
		return "WooCommerce " + label + ": imported as a draft; " + archive + " lists the products instead"
	}
	return "WooCommerce " + label + ": imported as a draft, it does not work without the shop"
}

// shopLine is the scan's line about the shop, "" for a site without one.
func shopLine(d *Dump, products int) string {
	if d.Detect.Shop == "" {
		return ""
	}
	parts := []string{d.Detect.Shop + ": shop functions do not come across, as Hatamoto has no shop.", "Orders, customers, coupons, payments, stock and product variations stay in WordPress."}
	switch {
	case products == 1:
		parts = append(parts, "1 product comes across as a page with its text, pictures and categories, without a price or an Add to cart button.")
	case products > 1:
		parts = append(parts, fmt.Sprintf("%d products come across as pages with their text, pictures and categories, without prices or an Add to cart button.", products))
	}
	if out := shopPageNames(d.WooPages); len(out) > 0 {
		parts = append(parts, "The "+joinAnd(out)+" "+pluralWord(len(out), "page is", "pages are")+" left out.")
	}
	if drafts := shopPageNames(d.Items); len(drafts) > 0 {
		parts = append(parts, "The "+joinAnd(drafts)+" "+pluralWord(len(drafts), "page is imported as a draft.", "pages are imported as drafts."))
	}
	return strings.Join(parts, " ")
}

// shopPageNames names the roles of the shop pages among items, in shop order.
func shopPageNames(items []Item) []string {
	var roles []string
	for _, it := range items {
		if it.ShopRole != "" && it.Status != wpTrash && !slices.Contains(roles, it.ShopRole) {
			roles = append(roles, it.ShopRole)
		}
	}
	sort.Slice(roles, func(i, j int) bool { return shopRoleOrder(roles[i]) < shopRoleOrder(roles[j]) })
	for i, role := range roles {
		roles[i] = strings.TrimSuffix(shopRoleLabel[role], " page")
	}
	return roles
}

// shopSlugRole is the role of a page left out by its standard address.
var shopSlugRole = map[string]string{"cart": shopRoleCart, "checkout": shopRoleCheckout, "my-account": shopRoleAccount}

// shopSystemPage reports the pages that do nothing without the shop and are
// left out by default.
func shopSystemPage(role string) bool {
	return role == shopRoleCart || role == shopRoleCheckout || role == shopRoleAccount
}

// leftOutShopPage finds a page that leaveOutByDefault set aside.
func leftOutShopPage(d *Dump, id string) (Item, bool) {
	if d == nil {
		return Item{}, false
	}
	i := slices.IndexFunc(d.WooPages, func(it Item) bool { return it.ID == id })
	if i < 0 {
		return Item{}, false
	}
	return d.WooPages[i], true
}

func shopRoleOrder(role string) int {
	for i, r := range []string{shopRoleShop, shopRoleCart, shopRoleCheckout, shopRoleAccount, shopRoleTracking} {
		if r == role {
			return i
		}
	}
	return 99
}

func pluralWord(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// shopProducts counts the WooCommerce products the import brings.
func shopProducts(d *Dump) int {
	if d.Detect.Shop == "" {
		return 0
	}
	n := 0
	for _, it := range d.Items {
		if it.Type == "product" && it.Status != wpTrash && it.Status != "auto-draft" {
			n++
		}
	}
	return n
}

// productArchive is the archive address of the products, "" when none.
func productArchive(d *Dump) string {
	for _, ct := range d.Detect.CustomTypes {
		if ct.Slug == "product" && ct.HasArchive && archiveSlugRe.MatchString(ct.ArchiveSlug) {
			return "/" + ct.ArchiveSlug
		}
	}
	return ""
}

// frontShopLine is the report line for a WordPress front page that was a
// WooCommerce page, which is a draft here and so cannot be the home page.
func frontShopLine(role, archive string) string {
	line := "home page kept: WordPress showed its WooCommerce " + shopRoleLabel[role] + " on the front page, which is a draft here because Hatamoto has no shop"
	if role == shopRoleShop && archive != "" {
		line += "; " + archive + " lists the products"
	}
	return line + ". Choose a home page under Settings > General."
}

// shopPaths maps the old address of each WooCommerce page to its role, for
// the URL audit.
func shopPaths(d *Dump) map[string]string {
	out := map[string]string{}
	for _, it := range d.Items {
		if it.ShopRole != "" && it.Link != "" {
			out[normPath(pathOf(it.Link))] = it.ShopRole
		}
	}
	return out
}

// explainShopPages gives the audit failures at the old address of a
// WooCommerce page, a draft here on purpose, their reason in place of a bare
// "answers 404".
func (a *AuditResult) explainShopPages(paths map[string]string) {
	if a == nil || len(paths) == 0 {
		return
	}
	for i, f := range a.Failures {
		if role, ok := paths[normPath(pathOf(f.URL))]; ok && f.Status == 404 {
			a.Failures[i].Reason = "WooCommerce " + shopRoleLabel[role] + ": imported as a draft, Hatamoto has no shop"
		}
	}
}

// shopMenuItem decides what becomes of a menu item that links a WooCommerce
// page: the shop page links the product archive when there is one, the
// others are left out (their pages are drafts). ok is false to leave it out.
func shopMenuItem(role, archive string) (path string, ok bool) {
	if role == shopRoleShop && archive != "" {
		return archive, true
	}
	return "", false
}
