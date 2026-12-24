package wpimport

import "slices"

// Selection narrows a Dump to what the owner chose to import.
type Selection struct {
	// Types lists the post types to import ("post", "page", a custom type);
	// nil means every type except those left out by default (offByDefault).
	Types []string
	// Drafts includes drafts, pending, private and password-protected items
	// (imported as drafts). Off, they are left out.
	Drafts bool
	// Menus includes the navigation menus.
	Menus bool
	// WooPages imports the WooCommerce cart, checkout and account pages the
	// source set aside (Dump.WooPages). Off, they stay out.
	WooPages bool
}

// AllSelected imports every type except the default-off plugin types, with
// drafts and menus, and without the WooCommerce pages (set WooPages for them).
func AllSelected() Selection { return Selection{Drafts: true, Menus: true} }

// Apply removes what the selection leaves out of d. It never changes the
// site-level data, authors or terms. The list of old URLs keeps what was left
// out, so the audit shows it as not covered; the one change is that WooPages
// adds the published links of the pages it brings back. A type left out by
// default stays out when Types is nil, and the custom types left out get no
// content type.
func (s Selection) Apply(d *Dump) {
	if s.WooPages && len(d.WooPages) > 0 {
		d.Items = append(d.Items, d.WooPages...)
		d.OldURLs = append(d.OldURLs, publishedLinks(d.WooPages)...)
		d.WooPages = nil
	}
	keep := func(t string) bool { return !d.offByDefault(t) }
	if s.Types != nil {
		set := map[string]bool{}
		for _, t := range s.Types {
			set[t] = true
		}
		keep = func(t string) bool { return set[t] }
	}
	d.Items = filterItems(d.Items, func(it Item) bool { return keep(it.Type) })
	d.Detect.CustomTypes = slices.DeleteFunc(d.Detect.CustomTypes, func(ct CustomType) bool { return !keep(ct.Slug) })
	if !s.Drafts {
		d.Items = filterItems(d.Items, func(it Item) bool {
			return !it.Protected && it.Status != wpDraft && it.Status != wpPending && it.Status != wpPrivate
		})
	}
	if !s.Menus {
		d.Menus = nil
	}
}

func filterItems(items []Item, keep func(Item) bool) []Item {
	out := make([]Item, 0, len(items))
	for _, it := range items {
		if keep(it) {
			out = append(out, it)
		}
	}
	return out
}
