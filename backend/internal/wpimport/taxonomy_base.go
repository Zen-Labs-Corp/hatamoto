package wpimport

import (
	"strings"

	"hatamoto.dev/core/internal/taxonomy"
)

// A Hatamoto term kind is also the first segment of its archive addresses
// (/genre/jazz/). WordPress gives a taxonomy an address base of its own, often
// unlike its name: WooCommerce's product_cat lives at /product-category/,
// and a CPT UI taxonomy ride_region at whatever its rewrite slug says. Named
// after the taxonomy, every archive moved to an address with the taxonomy name in it, such as
// /product_cat/bikes/ behind a redirect. taxonomyKinds reads the base from the
// links of the terms instead, so the archives keep their WordPress address.

// taxonomyKinds maps a custom taxonomy to the term kind that keeps its
// WordPress archive address: the one-segment base its top-level terms share
// (/product-category/bikes/ gives "product-category"). A taxonomy is left out,
// and keeps the kind named after it, when its base is not one segment (plain
// permalinks, a base with a slash), the terms disagree, the base is not a
// valid kind (too long, a reserved address such as /feed/ or /page/) or it is
// the kind of a built-in or of another taxonomy. Categories and tags keep the
// built-in kinds: a changed category base is redirected as before.
func taxonomyKinds(d *Dump) map[string]string {
	votes := map[string]map[string]int{} // taxonomy -> base -> top-level terms
	for _, t := range d.Terms {
		if t.ParentSlug != "" || t.Link == "" || t.Taxonomy == "category" || t.Taxonomy == "post_tag" {
			continue
		}
		base, ok := termBase(t, d.Site.HomePath)
		if !ok {
			continue
		}
		if votes[t.Taxonomy] == nil {
			votes[t.Taxonomy] = map[string]int{}
		}
		votes[t.Taxonomy][base]++
	}
	// An export file holds no term addresses. WooCommerce's product
	// categories and tags then take the bases WooCommerce ships with
	// (Settings > Permalinks shows them); a site that changed them gets the
	// same result as before this rule, an address that moved.
	if wooProducts(d) {
		for tax, base := range wooDefaultBases {
			if votes[tax] == nil && hasTermsOf(d, tax) {
				votes[tax] = map[string]int{base: 1}
			}
		}
	}
	cand := map[string]string{} // taxonomy -> base
	for tax, bases := range votes {
		if len(bases) != 1 {
			continue // the terms disagree: leave the name, the old addresses get redirects
		}
		base := sortedKeys(bases)[0]
		if base != termKind(tax) && taxonomy.ValidKind(base) {
			cand[tax] = base
		}
	}
	// A base may not be the kind of a built-in, of a taxonomy that keeps its
	// name, or of another taxonomy's base. Leaving one out gives its taxonomy
	// back its own name, which can clash with another base: repeat until none
	// is left out.
	for changed := true; changed; {
		changed = false
		used := map[string]int{taxonomy.KindCategory: 1, taxonomy.KindTag: 1}
		for _, t := range d.Terms {
			if _, ok := cand[t.Taxonomy]; !ok && t.Taxonomy != "category" && t.Taxonomy != "post_tag" {
				used[termKind(t.Taxonomy)] = 1
			}
		}
		for _, base := range cand {
			used[base]++
		}
		for _, tax := range sortedKeys(cand) {
			if used[cand[tax]] > 1 {
				delete(cand, tax)
				changed = true
			}
		}
	}
	return cand
}

// wooDefaultBases are WooCommerce's own archive bases for its taxonomies.
var wooDefaultBases = map[string]string{"product_cat": "product-category", "product_tag": "product-tag"}

// wooProducts reports whether the dump has WooCommerce products.
func wooProducts(d *Dump) bool {
	for _, it := range d.Items {
		if it.Type == "product" {
			return true
		}
	}
	return false
}

// hasTermsOf reports whether the dump has terms of tax, none of them with an
// address (an export file).
func hasTermsOf(d *Dump, tax string) bool {
	found := false
	for _, t := range d.Terms {
		if t.Taxonomy == tax {
			if t.Link != "" {
				return false
			}
			found = true
		}
	}
	return found
}

// termBase is the one segment before a top-level term's slug in its link
// ("/product-category/bikes/" gives "product-category"), read below the
// WordPress home path; ok is false for any other shape.
func termBase(t Term, home string) (string, bool) {
	segs := splitPath(underHome(normPath(pathOf(t.Link)), home))
	if len(segs) != 2 || !strings.EqualFold(decodeSlug(segs[1]), decodeSlug(t.Slug)) {
		return "", false
	}
	return strings.ToLower(decodeSlug(segs[0])), true
}

// kindOf is the term kind of a WordPress taxonomy in this run.
func (r *Runner) kindOf(tax string) string {
	if k, ok := r.kinds[tax]; ok {
		return k
	}
	return termKind(tax)
}
