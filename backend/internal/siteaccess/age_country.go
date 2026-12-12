package siteaccess

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
	"golang.org/x/text/unicode/norm"
)

// maxAcceptLanguage caps the header read for the country preselect.
const maxAcceptLanguage = 1024

// Country is an ISO 3166-1 alpha-2 code with its display name.
type Country struct{ Code, Name string }

var (
	knownOnce  sync.Once
	knownCodes map[string]bool
)

// notCurrent lists codes CLDR flags as countries that ISO 3166-1 does not
// currently assign: groupings, exceptional reservations and retired codes that
// have no single successor (the ones with one fail the Canonicalize check).
var notCurrent = map[string]bool{
	"EZ": true, "UN": true,
	"AC": true, "CP": true, "DG": true, "EA": true, "IC": true, "TA": true,
	"AN": true, "CS": true, "YU": true, "SU": true,
}

func known() map[string]bool {
	knownOnce.Do(func() {
		knownCodes = map[string]bool{}
		en := display.English.Regions()
		for a := 'A'; a <= 'Z'; a++ {
			for b := 'A'; b <= 'Z'; b++ {
				code := string([]rune{a, b})
				r, err := language.ParseRegion(code)
				if err != nil || !r.IsCountry() || r.String() != code || r.Canonicalize() != r || notCurrent[code] || en.Name(r) == "" {
					continue
				}
				knownCodes[code] = true
			}
		}
	})
	return knownCodes
}

// CountryKnown reports whether code is a current ISO 3166-1 alpha-2 country code.
func CountryKnown(code string) bool { return known()[code] }

var countryLists sync.Map // lang string -> []Country

// Countries lists every country with its name in lang (English when lang is
// unknown), sorted by name for that language. The result is shared: callers
// must not modify it.
func Countries(lang string) []Country {
	if v, ok := countryLists.Load(lang); ok {
		return v.([]Country)
	}
	tag := language.Make(lang)
	names := display.Regions(tag)
	if names == nil {
		names = display.English.Regions()
	}
	list := make([]Country, 0, len(known()))
	for code := range known() {
		r, _ := language.ParseRegion(code)
		name := names.Name(r)
		if name == "" {
			name = display.English.Regions().Name(r)
		}
		list = append(list, Country{Code: code, Name: name})
	}
	key := tag.String()
	if _, ok := slices.BinarySearch(countryOrderTags(), key); !ok {
		key = orderKey(tag)
	}
	sortCountries(list, key)
	v, _ := countryLists.LoadOrStore(lang, list)
	return v.([]Country)
}

// countryOrderTags is countryOrderTagList split, the keys of the order table.
var countryOrderTags = sync.OnceValue(func() []string { return strings.Fields(countryOrderTagList) })

var orderTags = sync.OnceValues(func() ([]language.Tag, language.Matcher) {
	tags := display.Supported.Tags()
	return tags, language.NewMatcher(tags)
})

// orderKey is the display language whose country order applies to tag: the
// one display.Regions picks for it, or "en" when it has no names for tag.
func orderKey(tag language.Tag) string {
	tags, m := orderTags()
	if _, i, conf := m.Match(tag); conf != language.No && display.Regions(tag) != nil {
		return tags[i].String()
	}
	return "en"
}

// countryRank maps each country code to its place in the CLDR collation
// order of the country names in display language key, from the table in
// country_order_gen.go. That table holds what golang.org/x/text/collate
// gives for every display language, so the binary does not carry the
// collation tables (over a megabyte) for one dropdown.
func countryRank(key string) map[string]int {
	i, ok := slices.BinarySearch(countryOrderTags(), key)
	if !ok {
		i, _ = slices.BinarySearch(countryOrderTags(), "en")
	}
	order := countryOrders[countryOrderIndex[i]]
	rank := make(map[string]int, len(order))
	for pos := 0; pos < len(order); pos++ {
		at := int(order[pos]) * 2
		rank[countryOrderCodes[at:at+2]] = pos
	}
	return rank
}

// sortCountries puts list in the stored order for display language key.
// Countries the table does not know (a newer x/text added one) go after
// those, by name with accents and case folded away.
func sortCountries(list []Country, key string) {
	rank := countryRank(key)
	fold := cases.Fold()
	slices.SortFunc(list, func(a, b Country) int {
		ra, okA := rank[a.Code]
		rb, okB := rank[b.Code]
		switch {
		case okA && okB:
			return cmp.Compare(ra, rb)
		case okA != okB:
			if okA {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(foldName(fold, a.Name), foldName(fold, b.Name)), cmp.Compare(a.Code, b.Code))
	})
}

// foldName is the fallback sort key for a country name: decomposed,
// combining marks dropped, case folded.
func foldName(fold cases.Caser, name string) string {
	b := make([]rune, 0, len(name))
	for _, r := range norm.NFD.String(name) {
		if !unicode.Is(unicode.Mn, r) {
			b = append(b, r)
		}
	}
	return fold.String(string(b))
}

// PreferredCountry is the country named by the highest-ranked Accept-Language
// tag that carries an explicit region ("en-AU" gives "AU", a bare language gives ""),
// or "" when none does.
func PreferredCountry(acceptLanguage string) string {
	if len(acceptLanguage) > maxAcceptLanguage {
		acceptLanguage = acceptLanguage[:maxAcceptLanguage]
	}
	tags, _, err := language.ParseAcceptLanguage(acceptLanguage)
	if err != nil {
		return ""
	}
	for _, t := range tags {
		r, conf := t.Region()
		if conf != language.Exact {
			continue
		}
		if code := r.String(); CountryKnown(code) {
			return code
		}
	}
	return ""
}
