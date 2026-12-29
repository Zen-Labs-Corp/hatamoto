package i18n

import "strings"

// ThemeNamespace prefixes the built-in theme's string keys in a pack catalog:
// theme.default.breadcrumb_home translates the key breadcrumb_home.
const ThemeNamespace = "theme.default."

// Packs are compiled language packs: usable texts by normalized locale. Built
// by CompilePacks and never modified afterwards, so snapshots share them.
type Packs struct {
	core  map[string]map[string]string // locale -> Key(id, form) -> text
	theme map[string]map[string]string // locale -> built-in theme key -> text
	admin map[string]map[string]string // locale -> Key(id, form) -> text, admin scope
}

// Len is the number of locales with any usable text (public, theme or admin).
// It is nil-safe.
func (p *Packs) Len() int {
	if p == nil {
		return 0
	}
	locs := make(map[string]struct{}, len(p.core))
	for _, m := range []map[string]map[string]string{p.core, p.theme, p.admin} {
		for loc := range m {
			locs[loc] = struct{}{}
		}
	}
	return len(locs)
}

// publicLen is the number of locales with public or theme text: what the
// public resolver serves. Admin-only packs do not make it localized. It is
// nil-safe.
func (p *Packs) publicLen() int {
	if p == nil {
		return 0
	}
	locs := make(map[string]struct{}, len(p.core))
	for _, m := range []map[string]map[string]string{p.core, p.theme} {
		for loc := range m {
			locs[loc] = struct{}{}
		}
	}
	return len(locs)
}

// AdminTexts returns the compiled admin texts of locale, or nil when there are
// none. It is nil-safe; the map is shared and must not be modified.
func (p *Packs) AdminTexts(locale string) map[string]string {
	if p == nil {
		return nil
	}
	loc, ok := NormalizeLocale(locale)
	if !ok {
		return nil
	}
	return p.admin[loc]
}

// ThemeCatalog is the catalog of the built-in theme's strings under
// ThemeNamespace, so CheckPack can measure a pack's theme.default entries.
func ThemeCatalog(decl map[string]string) (*Catalog, error) {
	es := make([]Entry, 0, len(decl))
	for k, v := range decl {
		es = append(es, Entry{ID: ThemeNamespace + k, Text: v})
	}
	return NewCatalog(es...)
}

// CompilePacks checks each public pack file against cat (core strings) and,
// when theme is non-nil, against theme (built-in theme strings), and each admin
// pack file against the admin catalog, keeping the usable texts only. Files of
// another scope are skipped; when two files of a scope share a locale the first
// one wins. It returns nil when nothing is usable. Pack
// text is not run through the owner-override rules: it may hold &.
func CompilePacks(cat, theme *Catalog, files []*PackFile) *Packs {
	return compilePacks(cat, Admin(), theme, files)
}

func compilePacks(cat, adm, theme *Catalog, files []*PackFile) *Packs {
	p := &Packs{
		core:  map[string]map[string]string{},
		theme: map[string]map[string]string{},
		admin: map[string]map[string]string{},
	}
	seen, seenAdmin := map[string]bool{}, map[string]bool{}
	for _, f := range files {
		if f == nil {
			continue
		}
		if f.Scope == ScopeAdmin {
			r := adm.CheckPack(f)
			if r.Locale == "" || seenAdmin[r.Locale] {
				continue
			}
			seenAdmin[r.Locale] = true
			if len(r.Texts) > 0 {
				p.admin[r.Locale] = r.Texts
			}
			continue
		}
		if f.Scope != ScopePublic {
			continue
		}
		r := cat.CheckPack(f)
		if r.Locale == "" || seen[r.Locale] {
			continue
		}
		seen[r.Locale] = true
		if len(r.Texts) > 0 {
			p.core[r.Locale] = r.Texts
		}
		if theme == nil {
			continue
		}
		m := map[string]string{}
		for k, v := range theme.CheckPack(f).Texts {
			if key, ok := strings.CutPrefix(k, ThemeNamespace); ok {
				m[key] = v
			}
		}
		if len(m) > 0 {
			p.theme[r.Locale] = m
		}
	}
	if p.Len() == 0 {
		return nil
	}
	return p
}
