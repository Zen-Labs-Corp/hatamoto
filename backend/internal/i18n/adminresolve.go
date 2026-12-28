package i18n

import (
	"maps"
	"slices"
)

// CompilePacksWith is CompilePacks with the admin catalog given, for callers
// that check admin pack files against another catalog (tests, fixture stores).
func CompilePacksWith(cat, adm, theme *Catalog, files []*PackFile) *Packs {
	return compilePacks(cat, adm, theme, files)
}

// AdminLocales lists the locales with admin text, sorted. It is nil-safe.
func (p *Packs) AdminLocales() []string {
	if p == nil || len(p.admin) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(p.admin))
}

// NewAdminResolver resolves admin strings: the pack's admin text for the
// locale, then for its base language (same script), then the English text of
// adm. Public and theme pack text never reach it, and owner overrides do not
// apply to admin text.
func NewAdminResolver(adm *Catalog, packs *Packs) *Resolver {
	r := &Resolver{cat: adm, ov: Overrides{}}
	if packs != nil && len(packs.admin) > 0 {
		r.packs = &Packs{core: packs.admin} // an admin-only view: For reads packs.core
	}
	return r
}
