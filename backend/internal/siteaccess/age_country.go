package siteaccess

import (
	"sync"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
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
	cl := collate.New(tag)
	sortCountries(list, cl)
	v, _ := countryLists.LoadOrStore(lang, list)
	return v.([]Country)
}

func sortCountries(list []Country, cl *collate.Collator) {
	names := make([]string, len(list))
	for i, c := range list {
		names[i] = c.Name + "\x00" + c.Code
	}
	cl.SortStrings(names)
	byKey := make(map[string]Country, len(list))
	for _, c := range list {
		byKey[c.Name+"\x00"+c.Code] = c
	}
	for i, k := range names {
		list[i] = byKey[k]
	}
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
