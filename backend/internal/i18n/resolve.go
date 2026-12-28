package i18n

import (
	"maps"
	"math"
	"slices"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

// Overrides are owner texts: locale tag -> Key(id, form) -> text.
type Overrides map[string]map[string]string

// Resolver is immutable and safe for concurrent use; rebuild it to change
// overrides.
type Resolver struct {
	cat   *Catalog
	ov    Overrides // normalized locale keys, valid entries only, copied
	packs *Packs    // compiled language packs, shared; nil when none
}

// NewResolver normalizes locale keys (invalid ones are dropped), copies the
// maps and drops entries that fail cat.CheckOverride. When two raw keys
// normalize to one tag, the raw key that is already canonical wins a conflict;
// among non-canonical keys the last one in byte order wins.
func NewResolver(cat *Catalog, ov Overrides) *Resolver { return NewPackResolver(cat, ov, nil) }

// NewPackResolver is NewResolver plus compiled language packs. The packs are
// shared, not copied. Resolution order for a locale: owner text for the tag,
// owner text for its base language, pack text for the tag, pack text for its
// base language, English.
func NewPackResolver(cat *Catalog, ov Overrides, packs *Packs) *Resolver {
	r := &Resolver{cat: cat, ov: Overrides{}}
	if packs.publicLen() > 0 {
		r.packs = packs
	}
	canonical := func(raw, norm string) bool { return raw == norm }
	for pass := 0; pass < 2; pass++ { // non-canonical first, canonical last (wins)
		for _, raw := range slices.Sorted(maps.Keys(ov)) {
			texts := ov[raw]
			norm, ok := NormalizeLocale(raw)
			if !ok || canonical(raw, norm) != (pass == 1) {
				continue
			}
			for key, text := range texts {
				if cat.CheckOverride(key, text) != nil {
					continue
				}
				if r.ov[norm] == nil {
					r.ov[norm] = map[string]string{}
				}
				r.ov[norm][key] = text
			}
		}
	}
	return r
}

// HasOverrides reports whether r holds any valid override. It is nil-safe.
func (r *Resolver) HasOverrides() bool { return r != nil && len(r.ov) > 0 }

// Localized reports whether r holds owner or pack text. It is nil-safe.
func (r *Resolver) Localized() bool { return r != nil && (len(r.ov) > 0 || r.packs != nil) }

// Catalog returns the English catalog.
func (r *Resolver) Catalog() *Catalog { return r.cat }

// Localizer resolves strings for one locale. The zero value has no catalog:
// T returns the id.
type Localizer struct {
	r      *Resolver
	locale string
	layers [4]map[string]string // owner exact, owner base, pack exact, pack base; nil skipped
	theme  [2]map[string]string // pack texts of the built-in theme: exact, base
	tag    language.Tag         // set only when a layer exists
}

// IsZero reports whether l is the zero Localizer (no resolver).
func (l Localizer) IsZero() bool { return l.r == nil }

// For returns the localizer for locale. A resolver without overrides or packs
// returns before any parsing, so English costs no allocation.
func (r *Resolver) For(locale string) Localizer {
	l := Localizer{r: r, locale: locale}
	if !r.Localized() {
		return l
	}
	tag, ok := parseLocale(locale)
	if !ok {
		return l
	}
	exact := tag.String()
	base, _ := tag.Base()
	hasBase := base.String() != exact
	l.layers[0] = r.ov[exact]
	if hasBase {
		l.layers[1] = baseLayer(r.ov, tag, base)
	}
	if r.packs != nil {
		l.layers[2] = r.packs.core[exact]
		l.theme[0] = r.packs.theme[exact]
		if hasBase {
			l.layers[3] = baseLayer(r.packs.core, tag, base)
			l.theme[1] = baseLayer(r.packs.theme, tag, base)
		}
	}
	if l.Localized() {
		l.tag = tag
	}
	return l
}

// baseLayer returns the texts of the base language, only when it is
// written in the same script as tag: fr-CA falls back to fr, but zh-Hant-TW
// does not fall back to zh, nor sr-Latn to sr, nor az-Arab to az.
func baseLayer(ov map[string]map[string]string, tag language.Tag, base language.Base) map[string]string {
	m := ov[base.String()]
	if m == nil {
		return nil
	}
	ts, _ := tag.Script()
	bs, _ := language.Make(base.String()).Script()
	if ts != bs {
		return nil
	}
	return m
}

// Locale returns the locale this localizer was made for.
func (l Localizer) Locale() string { return l.locale }

// T returns the text for id: owner override for the locale, then for its base
// language, then the pack text for the locale, then for its base language,
// then the English text. An unknown id returns the id.
func (l Localizer) T(id string, args ...Arg) string {
	for _, layer := range l.layers {
		if text, ok := layer[id]; ok {
			return Format(text, args...)
		}
	}
	e, ok := l.r.catalog().Lookup(id)
	if !ok {
		return id
	}
	return Format(e.Text, args...)
}

// Override returns the owner text of id for the locale (exact tag, then base
// language), placeholders left in. Pack text is not included (see Text). ok is
// false when no owner text applies.
func (l Localizer) Override(id string) (string, bool) {
	for _, layer := range l.layers[:2] {
		if text, ok := layer[id]; ok {
			return text, true
		}
	}
	return "", false
}

// Text returns the owner or pack text of id for the locale, in resolution
// order, placeholders left in. ok is false when the English text applies.
func (l Localizer) Text(id string) (string, bool) {
	for _, layer := range l.layers {
		if text, ok := layer[id]; ok {
			return text, true
		}
	}
	return "", false
}

// Localized reports whether l holds owner or pack text of core strings for its
// locale. A pack that only carries theme.default text does not count (see
// ThemePack), unlike Resolver.Localized, which is true for any pack: that one
// decides the memoised path, this one whether core text can differ.
func (l Localizer) Localized() bool {
	return l.layers[0] != nil || l.layers[1] != nil || l.layers[2] != nil || l.layers[3] != nil
}

// ThemePack returns the pack texts of the built-in theme's strings for the
// locale (exact tag) and its base language. Either may be nil.
func (l Localizer) ThemePack() (exact, base map[string]string) { return l.theme[0], l.theme[1] }

// OrEnglish returns l, or English() for the zero Localizer.
func (l Localizer) OrEnglish() Localizer {
	if l.IsZero() {
		return English()
	}
	return l
}

// HasOverrides reports whether l holds owner text for its locale (exact tag or
// base language). Pack text does not count.
func (l Localizer) HasOverrides() bool { return l.layers[0] != nil || l.layers[1] != nil }

// Plural returns the text of id for count n. Each layer tries the locale's
// category, then its "other"; the English fallback uses English rules. {n} is
// filled from n unless args name it first.
func (l Localizer) Plural(id string, n int, args ...Arg) string {
	args = append(args[:len(args):len(args)], N(n))
	if l.Localized() {
		form := formName(plural.Cardinal.MatchPlural(l.tag, absInt(n), 0, 0, 0, 0))
		for _, layer := range l.layers {
			if text, ok := layer[Key(id, form)]; ok {
				return Format(text, args...)
			}
			if text, ok := layer[id]; ok {
				return Format(text, args...)
			}
		}
	}
	e, ok := l.r.catalog().Lookup(id)
	if !ok {
		return id
	}
	if text, ok := e.Plural[pluralTag(language.English, n)]; ok {
		return Format(text, args...)
	}
	return Format(e.Text, args...)
}

func (r *Resolver) catalog() *Catalog {
	if r == nil {
		return nil
	}
	return r.cat
}

// absInt is |n|; math.MinInt has no positive counterpart and clamps to
// math.MaxInt (the plural tables panic on a negative index).
func absInt(n int) int {
	if n == math.MinInt {
		return math.MaxInt
	}
	if n < 0 {
		return -n
	}
	return n
}
