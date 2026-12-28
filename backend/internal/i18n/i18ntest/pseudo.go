// Package i18ntest generates pseudo-locale language packs for tests. No pseudo
// text ships: the generator runs only in tests.
package i18ntest

import (
	"strings"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

const (
	// PseudoTag is a left-to-right tag with a private-use region.
	PseudoTag = "en-XA"
	// MirroredTag names an explicit right-to-left script (i18n.IsRTL is by script).
	MirroredTag = "en-Arab-XB"
)

var accents = map[rune]rune{
	'a': 'á', 'e': 'é', 'i': 'í', 'o': 'ó', 'u': 'ú', 'c': 'ç', 'n': 'ñ',
	'A': 'Á', 'E': 'É', 'I': 'Í', 'O': 'Ó', 'U': 'Ú', 'C': 'Ç', 'N': 'Ñ',
	'y': 'ý', 's': 'š', 'z': 'ž',
}

// wrap accents the letters outside {placeholders}, pads about 30% with '~' and
// wraps the text in open and closing.
func wrap(s, open, closing string) string {
	var b strings.Builder
	b.WriteString(open)
	in := false
	n := 0
	for _, r := range s {
		switch {
		case r == '{':
			in = true
		case r == '}':
			in = false
		case !in:
			if a, ok := accents[r]; ok {
				r = a
			}
		}
		b.WriteRune(r)
		n++
	}
	b.WriteString(strings.Repeat("~", (n*3+9)/10))
	b.WriteString(closing)
	return b.String()
}

// Pseudo accents the letters outside {placeholders}, pads and wraps in [ ].
func Pseudo(s string) string { return wrap(s, "[", "]") }

// Mirrored is Pseudo with the brackets swapped, so the two packs differ. It
// adds no bidi controls, which a pack refuses.
func Mirrored(s string) string { return wrap(s, "]", "[") }

// PackFile translates every entry of c with text, plus the plural forms tag
// needs (PluralForms minus "other"), each with Source set to the SourceHash.
func PackFile(c *i18n.Catalog, scope, tag string, text func(string) string) i18n.PackFile {
	f := i18n.PackFile{Format: i18n.FileFormat, Scope: scope, Locale: tag}
	for _, e := range c.Entries() {
		pe := i18n.PackEntry{ID: e.ID, Text: text(e.Text), Source: i18n.SourceHash(e)}
		if len(e.Plural) > 0 {
			pe.Plural = map[string]string{}
			for _, form := range i18n.PluralForms(tag) {
				if form == "other" {
					continue
				}
				src, ok := e.Plural[form]
				if !ok {
					src = e.Text
				}
				pe.Plural[form] = text(src)
			}
		}
		f.Entries = append(f.Entries, pe)
	}
	return f
}

type manifest struct {
	Tag     string `json:"tag"`
	Version string `json:"version"`
	Format  int    `json:"format"`
}

// Files is a language pack's file map: language-pack.json plus
// catalog/<scope>.json for each non-nil catalog.
func Files(tag, version string, format int, catalogs ...*i18n.PackFile) (map[string][]byte, error) {
	m, err := jsonx.Marshal(manifest{Tag: tag, Version: version, Format: format})
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{"language-pack.json": m}
	for _, c := range catalogs {
		if c == nil {
			continue
		}
		b, err := jsonx.Indent(c)
		if err != nil {
			return nil, err
		}
		files["catalog/"+c.Scope+".json"] = append(b, '\n')
	}
	return files, nil
}
