package i18n

import (
	"fmt"
	"maps"
	"slices"
)

// ImportRows turns a translated catalog file into override rows (Key ->
// text). Empty texts and texts equal to the English source are skipped. Every
// problem is returned in entry order; callers write nothing when errs is
// non-empty.
func (c *Catalog) ImportRows(f *File) (rows map[string]string, skipped int, errs []error) {
	rows = map[string]string{}
	seen := map[string]bool{}
	for _, e := range f.Entries {
		if seen[e.ID] {
			errs = append(errs, fmt.Errorf("%s: duplicate id", e.ID))
			continue
		}
		seen[e.ID] = true
		src, ok := c.Lookup(e.ID)
		if !ok {
			errs = append(errs, fmt.Errorf("unknown string id %q", e.ID))
			continue
		}
		add := func(form, text, english string) {
			if text == "" || text == english {
				skipped++
				return
			}
			key := Key(e.ID, form)
			if err := c.CheckOverride(key, text); err != nil {
				errs = append(errs, err)
				return
			}
			rows[key] = text
		}
		add("other", e.Text, src.Text)
		for _, form := range slices.Sorted(maps.Keys(e.Plural)) {
			if !slices.Contains(categories, form) {
				errs = append(errs, fmt.Errorf("%s: plural key %q is not a plural category (the other form goes in text)", e.ID, form))
				continue
			}
			add(form, e.Plural[form], src.Plural[form])
		}
	}
	return rows, skipped, errs
}
