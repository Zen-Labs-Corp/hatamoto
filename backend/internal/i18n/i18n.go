// Package i18n is a leaf package for public core strings: stable IDs, text and
// placeholder validation, CLDR plural categories and locale helpers. It
// imports only the standard library, golang.org/x/text and internal/themestrings.
//
// Locale fallback is exact tag, then base language, then English. The base
// language is used only when it is written in the same script as the tag
// (compared after maximizing both), so fr-CA falls back to fr but zh-Hant-TW
// does not fall back to zh, sr-Latn not to sr and az-Arab not to az.
package i18n

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"

	"hatamoto.dev/core/internal/themestrings"
)

const (
	// MaxTextLen is the rune limit of one text (saved consent text is up to 500).
	MaxTextLen = 1000
	maxIDLen   = 128
	maxLocale  = 35
)

var (
	idRE = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)
	phRE = regexp.MustCompile(`\{([a-z][a-z0-9_]{0,31})\}`)
)

// ValidID reports whether id is a dotted lower-case string ID. The ":"
// character is reserved for plural keys.
func ValidID(id string) bool { return len(id) <= maxIDLen && idRE.MatchString(id) }

// ValidText applies the shared plain-text rules with the i18n length limit.
func ValidText(s string) error { return themestrings.ValidTextMax(s, MaxTextLen) }

// Placeholders returns the unique placeholder names of s, sorted; nil when none.
func Placeholders(s string) []string {
	var out []string
	for _, m := range phRE.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	if out == nil {
		return nil
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// CheckPlaceholders refuses a text that uses a placeholder the source lacks or
// drops one the source has. A plural form may drop {n}.
func CheckPlaceholders(source, text string, pluralForm bool) error {
	src, got := Placeholders(source), Placeholders(text)
	for _, n := range got {
		if !slices.Contains(src, n) {
			return fmt.Errorf("unknown placeholder {%s}", n)
		}
	}
	for _, n := range src {
		if !slices.Contains(got, n) && !(pluralForm && n == "n") {
			return fmt.Errorf("missing placeholder {%s}", n)
		}
	}
	return nil
}

// Arg is one named placeholder value. Values are plain strings: escaping is
// the caller's job.
type Arg struct{ Name, Value string }

// N is the {n} argument.
func N(n int) Arg { return Arg{"n", strconv.Itoa(n)} }

// A is a named argument.
func A(name, value string) Arg { return Arg{name, value} }

// Format replaces {name} placeholders from args (first match wins) and copies
// unknown or malformed braces verbatim.
func Format(s string, args ...Arg) string {
	if len(args) == 0 || !strings.Contains(s, "{") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '{' {
			if m := phRE.FindStringSubmatchIndex(s[i:]); m != nil && m[0] == 0 {
				name := s[i+m[2] : i+m[3]]
				if idx := slices.IndexFunc(args, func(a Arg) bool { return a.Name == name }); idx >= 0 {
					b.WriteString(args[idx].Value)
					i += m[1]
					continue
				}
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// NormalizeLocale canonicalizes a locale tag (trim, "_" to "-", language.Parse).
func NormalizeLocale(s string) (string, bool) {
	tag, ok := parseLocale(s)
	if !ok {
		return "", false
	}
	return tag.String(), true
}

func parseLocale(s string) (language.Tag, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), "_", "-")
	if s == "" || len(s) > maxLocale {
		return language.Und, false
	}
	tag, err := language.Parse(s)
	if err != nil || tag == language.Und {
		return language.Und, false
	}
	return tag, true
}

// PluralForm returns the CLDR cardinal category of integer n for locale
// ("zero", "one", "two", "few", "many" or "other"). An invalid locale uses
// English rules.
func PluralForm(locale string, n int) string {
	tag, ok := parseLocale(locale)
	if !ok {
		tag = language.English
	}
	return pluralTag(tag, n)
}

var formsMemo sync.Map // normalised tag -> []string

// PluralForms returns the CLDR categories locale uses for integer counts, in
// CLDR order, always ending with "other" (the bare key and the fallback).
func PluralForms(locale string) []string {
	key, ok := NormalizeLocale(locale)
	if !ok {
		key = "en"
	}
	if v, ok := formsMemo.Load(key); ok {
		return slices.Clone(v.([]string))
	}
	seen := map[string]bool{}
	for n := 0; n <= 1000; n++ {
		seen[PluralForm(key, n)] = true
	}
	seen[PluralForm(key, 1_000_000)] = true
	var out []string
	for _, c := range categories {
		if seen[c] {
			out = append(out, c)
		}
	}
	out = append(out, "other")
	formsMemo.Store(key, out)
	return slices.Clone(out)
}

func pluralTag(tag language.Tag, n int) string {
	return formName(plural.Cardinal.MatchPlural(tag, absInt(n), 0, 0, 0, 0))
}

func formName(f plural.Form) string {
	switch f {
	case plural.Zero:
		return "zero"
	case plural.One:
		return "one"
	case plural.Two:
		return "two"
	case plural.Few:
		return "few"
	case plural.Many:
		return "many"
	}
	return "other"
}

// rtlScripts are the ISO 15924 scripts in modern use that are written right
// to left. It lists scripts, not languages: a locale is right to left when
// its script (explicit, or the CLDR likely script) is in this set.
var rtlScripts = func() map[language.Script]bool {
	m := map[language.Script]bool{}
	for _, c := range strings.Fields("Adlm Arab Aran Hebr Mand Mend Nkoo Rohg Samr Syrc Syre Syrj Syrn Thaa Yezi") {
		m[language.MustParseScript(c)] = true
	}
	return m
}()

// IsRTL reports whether locale is written right to left. Invalid input is false.
func IsRTL(locale string) bool {
	tag, ok := parseLocale(locale)
	if !ok {
		return false
	}
	script, conf := tag.Script()
	return conf != language.No && rtlScripts[script]
}

// Dir returns "rtl" or "ltr" for locale.
func Dir(locale string) string {
	if IsRTL(locale) {
		return "rtl"
	}
	return "ltr"
}
