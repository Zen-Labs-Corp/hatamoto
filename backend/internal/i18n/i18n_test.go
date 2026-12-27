package i18n

import (
	"slices"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/text/language"
	"golang.org/x/text/unicode/bidi"
)

func TestValidID(t *testing.T) {
	good := []string{"core.consent.accept", "core.form.required", "a.b", "core.x_1.y2"}
	bad := []string{"", "core", "Core.x", "core.x:one", "core.", ".core", "core..x", "1a.b", "core.X", "a." + strings.Repeat("b", 127)}
	for _, id := range good {
		if !ValidID(id) {
			t.Errorf("ValidID(%q) = false", id)
		}
	}
	for _, id := range bad {
		if ValidID(id) {
			t.Errorf("ValidID(%q) = true", id)
		}
	}
	if !ValidID("a." + strings.Repeat("b", 126)) {
		t.Error("128 bytes refused")
	}
}

func TestValidText(t *testing.T) {
	for s, ok := range map[string]bool{
		"": false, "plain": true, "a<b": false, "a>b": false, "a&b": false, "a\x07b": false,
		strings.Repeat("x", 1000): true, strings.Repeat("x", 1001): false,
	} {
		if err := ValidText(s); (err == nil) != ok {
			t.Errorf("ValidText(len %d %q) = %v, want ok=%v", len(s), s[:min(len(s), 6)], err, ok)
		}
	}
}

func TestFormat(t *testing.T) {
	cases := []struct {
		in   string
		args []Arg
		want string
	}{
		{"{n} items", []Arg{N(3)}, "3 items"},
		{"{label} is required", []Arg{A("label", "Name")}, "Name is required"},
		{"{n} of {m}", []Arg{N(1), A("m", "4")}, "1 of 4"},
		{"{n}{n}", []Arg{N(2)}, "22"},
		{"{x} kept", []Arg{N(1)}, "{x} kept"},
		{"a { b", []Arg{N(1)}, "a { b"},
		{"{Label}", []Arg{A("Label", "v")}, "{Label}"},
		{"{n", []Arg{N(1)}, "{n"},
		{"{{n}}", []Arg{N(1)}, "{1}"},
		{"{n}", []Arg{A("n", "first"), N(2)}, "first"},
	}
	for _, c := range cases {
		if got := Format(c.in, c.args...); got != c.want {
			t.Errorf("Format(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := Format("{n}"); got != "{n}" {
		t.Errorf("no args: %q", got)
	}
	if a := testing.AllocsPerRun(100, func() { _ = Format("{n}") }); a != 0 {
		t.Errorf("no args allocs = %v", a)
	}
	args := []Arg{{"n", "1"}}
	if a := testing.AllocsPerRun(100, func() { _ = Format("no braces", args...) }); a != 0 {
		t.Errorf("no brace allocs = %v", a)
	}
}

func TestCheckPlaceholders(t *testing.T) {
	cases := []struct {
		src, text string
		plural    bool
		wantErr   string
	}{
		{"Hi {label}", "[fr] Hi {label}", false, ""},
		{"Hi {label}", "[fr] Hi {other}", false, "unknown placeholder {other}"},
		{"Hi {label}", "[fr] Hi", false, "missing placeholder {label}"},
		{"Hi", "[fr] Hi {n}", false, "unknown placeholder {n}"},
		{"{n} items", "[fr] one item", true, ""},
		{"{n} items", "[fr] one item", false, "missing placeholder {n}"},
		{"{n} of {m}", "[fr] one", true, "missing placeholder {m}"},
	}
	for _, c := range cases {
		err := CheckPlaceholders(c.src, c.text, c.plural)
		if (err == nil) != (c.wantErr == "") || (err != nil && err.Error() != c.wantErr) {
			t.Errorf("CheckPlaceholders(%q,%q,%v) = %v, want %q", c.src, c.text, c.plural, err, c.wantErr)
		}
	}
}

func TestPluralForm(t *testing.T) {
	cases := []struct {
		loc  string
		n    int
		want string
	}{
		{"en", 1, "one"}, {"en", 2, "other"}, {"en", 0, "other"},
		{"pl", 1, "one"}, {"pl", 2, "few"}, {"pl", 5, "many"}, {"pl", 22, "few"},
		{"ar", 0, "zero"}, {"ar", 1, "one"}, {"ar", 2, "two"}, {"ar", 3, "few"}, {"ar", 11, "many"}, {"ar", 100, "other"},
		{"", 1, "one"}, {"x", 2, "other"}, {"en", -1, "one"},
	}
	for _, c := range cases {
		if got := PluralForm(c.loc, c.n); got != c.want {
			t.Errorf("PluralForm(%q,%d) = %q, want %q", c.loc, c.n, got, c.want)
		}
	}
}

func TestNormalizeLocale(t *testing.T) {
	for in, want := range map[string]string{"FR_ca": "fr-CA", "iw": "he", " en ": "en"} {
		if got, ok := NormalizeLocale(in); !ok || got != want {
			t.Errorf("NormalizeLocale(%q) = %q,%v want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "x", "und", strings.Repeat("a", 40)} {
		if _, ok := NormalizeLocale(in); ok {
			t.Errorf("NormalizeLocale(%q) accepted", in)
		}
	}
}

func TestDir(t *testing.T) {
	for _, l := range strings.Fields("ar he iw dv syr nqo ff-Adlm ku-Arab ur ur-Aran syr-Syre syr-Syrj syr-Syrn") {
		if Dir(l) != "rtl" || !IsRTL(l) {
			t.Errorf("%q not rtl", l)
		}
	}
	for _, l := range []string{"en", "fr-CA", "sr-Latn", "zh-Hant-TW", "", "x"} {
		if Dir(l) != "ltr" || IsRTL(l) {
			t.Errorf("%q not ltr", l)
		}
	}
}

// rtlUnicodeName maps each ISO 15924 code to its Unicode script table name
// (x/text has no such mapping).
var rtlUnicodeName = map[string]string{
	"Adlm": "Adlam", "Arab": "Arabic", "Aran": "Arabic", "Hebr": "Hebrew", "Mand": "Mandaic",
	"Mend": "Mende_Kikakui", "Nkoo": "Nko", "Rohg": "Hanifi_Rohingya",
	"Samr": "Samaritan", "Syrc": "Syriac", "Syre": "Syriac", "Syrj": "Syriac",
	"Syrn": "Syriac", "Thaa": "Thaana", "Yezi": "Yezidi",
}

var ltrUnicodeName = map[string]string{
	"Latn": "Latin", "Cyrl": "Cyrillic", "Grek": "Greek", "Deva": "Devanagari", "Hani": "Han",
}

// bidiCounts counts the letters of a Unicode script by right-to-left (R, AL)
// and left-to-right (L) bidi class.
func bidiCounts(t *testing.T, name string) (rtl, ltr int) {
	t.Helper()
	tab := unicode.Scripts[name]
	if tab == nil {
		t.Fatalf("no unicode table %q", name)
	}
	count := func(r rune) {
		if !unicode.IsLetter(r) {
			return
		}
		prop, _ := bidi.LookupRune(r)
		switch prop.Class() {
		case bidi.R, bidi.AL:
			rtl++
		case bidi.L:
			ltr++
		}
	}
	for _, rg := range tab.R16 {
		for r := rune(rg.Lo); r <= rune(rg.Hi); r += rune(rg.Stride) {
			count(r)
		}
	}
	for _, rg := range tab.R32 {
		for r := rune(rg.Lo); r <= rune(rg.Hi); r += rune(rg.Stride) {
			count(r)
		}
	}
	return rtl, ltr
}

func TestRTLScriptsMatchUnicodeBidi(t *testing.T) {
	if len(rtlUnicodeName) != len(rtlScripts) {
		t.Fatalf("fixture has %d scripts, rtlScripts %d", len(rtlUnicodeName), len(rtlScripts))
	}
	for code, name := range rtlUnicodeName {
		if !rtlScripts[language.MustParseScript(code)] {
			t.Errorf("%s missing from rtlScripts", code)
		}
		if r, l := bidiCounts(t, name); r <= l {
			t.Errorf("%s (%s): R/AL %d <= L %d", code, name, r, l)
		}
	}
	for code, name := range ltrUnicodeName {
		if rtlScripts[language.MustParseScript(code)] {
			t.Errorf("%s in rtlScripts", code)
		}
		if r, l := bidiCounts(t, name); l <= r {
			t.Errorf("%s (%s): L %d <= R/AL %d", code, name, l, r)
		}
	}
}

func TestPluralForms(t *testing.T) {
	for locale, want := range map[string][]string{
		"en": {"one", "other"},
		"fr": {"one", "other"},
		"pl": {"one", "few", "many", "other"},
		"ar": {"zero", "one", "two", "few", "many", "other"},
		"":   {"one", "other"},
		"!!": {"one", "other"},
	} {
		if got := PluralForms(locale); !slices.Equal(got, want) {
			t.Errorf("PluralForms(%q) = %v, want %v", locale, got, want)
		}
	}
}
