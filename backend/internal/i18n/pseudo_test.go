package i18n

import (
	"slices"
	"strings"
	"testing"
)

// A pseudo-locale proves that every public ID can be translated: a file made
// from the English catalog (accented letters, padded, in brackets) passes the
// import path, and once imported every ID and plural form resolves to its
// pseudo text. The generator lives in this test only; no pseudo text ships.

const pseudoTag = "en-XA" // private-use region; qps-ploc does not parse (language.Parse)

var accents = map[rune]rune{
	'a': 'á', 'e': 'é', 'i': 'í', 'o': 'ó', 'u': 'ú', 'c': 'ç', 'n': 'ñ',
	'A': 'Á', 'E': 'É', 'I': 'Í', 'O': 'Ó', 'U': 'Ú', 'C': 'Ç', 'N': 'Ñ',
	'y': 'ý', 's': 'š', 'z': 'ž',
}

// pseudo accents the letters outside {placeholders}, pads about 30% with '~'
// and wraps the text in [ ].
func pseudo(s string) string {
	var b strings.Builder
	b.WriteByte('[')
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
	b.WriteByte(']')
	return b.String()
}

// pseudoFile is the en-XA translation of c: every entry, and every plural form
// en-XA uses for the entries that have plural forms.
func pseudoFile(c *Catalog) File {
	f := File{Format: FileFormat, Scope: ScopePublic, Locale: pseudoTag}
	for _, e := range c.Entries() {
		pe := Entry{ID: e.ID, Text: pseudo(e.Text)}
		if len(e.Plural) > 0 {
			pe.Plural = map[string]string{}
			for _, form := range PluralForms(pseudoTag) {
				if form == "other" {
					continue
				}
				text, ok := e.Plural[form]
				if !ok {
					text = e.Text
				}
				pe.Plural[form] = pseudo(text)
			}
		}
		f.Entries = append(f.Entries, pe)
	}
	return f
}

// argsFor names every placeholder of s, except {n} when the call adds it.
func argsFor(s string, withN bool) []Arg {
	var args []Arg
	for _, name := range Placeholders(s) {
		switch {
		case name == "n" && withN:
			args = append(args, N(3))
		case name != "n":
			args = append(args, A(name, "X"))
		}
	}
	return args
}

func TestPseudoLocaleCoversCatalog(t *testing.T) {
	cat := Public()
	f := pseudoFile(cat)
	want := 0
	for _, e := range f.Entries {
		want += 1 + len(e.Plural)
	}
	b, err := MarshalFile(f)
	if err != nil {
		t.Fatal(err)
	}
	f2, err := ParseFile(b)
	if err != nil {
		t.Fatalf("round trip: %v", err)
	}
	rows, skipped, errs := cat.ImportRows(f2)
	if len(errs) != 0 || skipped != 0 {
		t.Fatalf("import: %d skipped, errors %v", skipped, errs)
	}
	if len(rows) != want {
		t.Fatalf("import kept %d rows, generated %d", len(rows), want)
	}

	l := NewResolver(cat, Overrides{pseudoTag: rows}).For(pseudoTag)
	en := English()
	var english []string // IDs left in English: must stay empty
	for _, e := range cat.Entries() {
		args := argsFor(e.Text, true)
		if got := l.T(e.ID, args...); got != Format(pseudo(e.Text), args...) || got == en.T(e.ID, args...) {
			english = append(english, e.ID)
			continue
		}
		if len(e.Plural) == 0 {
			continue
		}
		for _, n := range []int{0, 1, 2, 5} {
			src, ok := e.Plural[PluralForm(pseudoTag, n)]
			if !ok {
				src = e.Text
			}
			pargs := append(argsFor(src, false), N(n))
			if got := l.Plural(e.ID, n, argsFor(src, false)...); got != Format(pseudo(src), pargs...) || got == en.Plural(e.ID, n, argsFor(src, false)...) {
				english = append(english, e.ID+" (plural)")
				break
			}
		}
	}
	if len(english) != 0 {
		slices.Sort(english)
		t.Errorf("IDs left in English for %s: %v", pseudoTag, english)
	}
}
