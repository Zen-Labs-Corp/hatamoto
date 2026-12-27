package i18n

import (
	"strings"
	"testing"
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
