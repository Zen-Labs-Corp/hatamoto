package i18n

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestLanguagePackFile(t *testing.T) {
	head := `{"format":1,"scope":"public","locale":"fr","entries":`
	one := func(entry string) string { return head + `[` + entry + `]}` }
	many := func(n int) string {
		var b strings.Builder
		b.WriteString(head + "[")
		for i := 0; i < n; i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `{"id":"core.t.i%d","text":"T"}`, i)
		}
		b.WriteString("]}")
		return b.String()
	}
	cases := map[string]struct{ in, want string }{
		"good with ampersand": {one(`{"id":"core.t.a","text":"T1 &","source":"0123456789abcdef"}`), ""},
		"empty text ok":       {one(`{"id":"core.t.a","text":""}`), ""},
		"scope admin":         {`{"format":1,"scope":"admin","locale":"fr","entries":[]}`, ""},
		"unknown member":      {`{"format":1,"scope":"public","locale":"fr","entries":[],"x":1}`, "x"},
		"duplicate name":      {`{"format":1,"format":1,"scope":"public","locale":"fr","entries":[]}`, "duplicate"},
		"trailing data":       {head + `[]} {}`, "after"},
		"over 8 MiB":          {head + `[` + strings.Repeat(" ", PackMaxBytes) + `]}`, "limit"},
		"20000 entries":       {many(PackMaxEntries), ""},
		"20001 entries":       {many(PackMaxEntries + 1), "20001 entries"},
		"1000 runes":          {one(`{"id":"core.t.a","text":"` + strings.Repeat("x", 1000) + `"}`), ""},
		"1001 runes":          {one(`{"id":"core.t.a","text":"` + strings.Repeat("x", 1001) + `"}`), "core.t.a"},
		"lt":                  {one(`{"id":"core.t.a","text":"a<b"}`), "core.t.a"},
		"gt":                  {one(`{"id":"core.t.a","text":"a>b"}`), "core.t.a"},
		"invalid utf-8":       {one("{\"id\":\"core.t.a\",\"text\":\"\xff\"}"), "UTF-8"},
		"control":             {one(`{"id":"core.t.a","text":"a\u0007b"}`), "core.t.a"},
		"plural text bad":     {one(`{"id":"core.t.a","text":"T","plural":{"one":"<"}}`), "core.t.a:one"},
		"bad id":              {one(`{"id":"Bad Id","text":"T"}`), "Bad Id"},
		"duplicate id":        {one(`{"id":"core.t.a","text":"T"},{"id":"core.t.a","text":"U"}`), "duplicate id"},
		"plural other":        {one(`{"id":"core.t.a","text":"T","plural":{"other":"T"}}`), "other"},
		"plural several":      {one(`{"id":"core.t.a","text":"T","plural":{"several":"T"}}`), "several"},
		"bad source":          {one(`{"id":"core.t.a","text":"T","source":"ABC"}`), "source"},
		"bad scope":           {`{"format":1,"scope":"x","locale":"fr","entries":[]}`, "scope"},
		"bad locale":          {`{"format":1,"scope":"public","locale":"!!","entries":[]}`, "locale"},
		"format 0":            {`{"scope":"public","locale":"fr","entries":[]}`, "catalog format 0, this core reads 1"},
		"format 2":            {`{"format":2,"scope":"public","locale":"fr","entries":[],"meta":1}`, "catalog format 2, this core reads 1"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f, err := ParsePackFile([]byte(tc.in))
			if tc.want == "" {
				if err != nil || f == nil {
					t.Fatalf("want ok, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want it to contain %q", err, tc.want)
			}
		})
	}

	_, err := ParsePackFile([]byte(`{"scope":"public","locale":"fr","entries":[]}`))
	var fe0 *FormatError
	if !errors.As(err, &fe0) || fe0.Got != 0 {
		t.Fatalf("format 0: want *FormatError, got %#v", err)
	}

	_, err = ParsePackFile([]byte(`{"format":2,"scope":"public","locale":"fr","entries":[]}`))
	var fe *FormatError
	if !errors.As(err, &fe) || fe.Got != 2 {
		t.Fatalf("want *FormatError, got %#v", err)
	}
}

func TestLanguagePackSourceHash(t *testing.T) {
	e := Entry{ID: "core.t.a", Text: "{n} items", Plural: map[string]string{"one": "{n} item"}}
	const golden = "e45b2c9a94c90db3"
	got := SourceHash(e)
	if got != golden {
		t.Fatalf("SourceHash = %s, want %s", got, golden)
	}
	if !sourceRE.MatchString(got) {
		t.Fatalf("hash %q is not 16 hex", got)
	}
	e.Plural = map[string]string{"one": "{n} items"}
	if SourceHash(e) == got {
		t.Fatal("hash did not change with a plural form")
	}
}

func TestLanguagePackEntryCapDuringDecode(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"format":1,"scope":"public","locale":"fr","entries":[`)
	for i := 0; i <= PackMaxEntries; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{}`)
	}
	// Entries with a malformed tail: the typed decode would fail on it, so a
	// count error proves the cap fired before the full decode.
	b.WriteString(`, !!!]}`)
	_, err := ParsePackFile([]byte(b.String()))
	if err == nil || !strings.Contains(err.Error(), "entries, the limit is") {
		t.Fatalf("want the entry cap error, got %v", err)
	}
}

func TestLanguagePackEntryCapCountsEveryElement(t *testing.T) {
	for name, elem := range map[string]string{"null": "null", "string": `"x"`, "number": "1", "array": "[1,[2]]", "bool": "true"} {
		in := `{"format":1,"scope":"public","locale":"fr","entries":[` +
			strings.Repeat(elem+",", PackMaxEntries+1) + ` !!!]}`
		_, err := ParsePackFile([]byte(in))
		if err == nil || !strings.Contains(err.Error(), "entries, the limit is") {
			t.Errorf("%s: want the entry cap error, got %v", name, err)
		}
	}
	// Other members do not count.
	in := `{"format":1,"scope":"public","locale":"fr","meta":[` + strings.Repeat("null,", PackMaxEntries+1) + `null],"entries":[]}`
	if _, err := ParsePackFile([]byte(in)); err == nil || strings.Contains(err.Error(), "entries, the limit is") {
		t.Errorf("non-entries member counted: %v", err)
	}
}

func TestLanguagePackReadBounded(t *testing.T) {
	b, err := ReadPackFile(strings.NewReader(strings.Repeat("x", PackMaxBytes)))
	if err != nil || len(b) != PackMaxBytes {
		t.Fatalf("at the limit: %d bytes, %v", len(b), err)
	}
	r := strings.NewReader(strings.Repeat("x", PackMaxBytes+10))
	if _, err := ReadPackFile(r); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("over the limit: %v", err)
	}
	if r.Len() < 9 {
		t.Fatalf("read %d bytes past the limit", 10-r.Len())
	}
}

func TestLanguagePackErrorClipsValues(t *testing.T) {
	long := strings.Repeat("é", 500)
	head := `{"format":1,"scope":"public","locale":"fr","entries":`
	for name, in := range map[string]string{
		"scope":  `{"format":1,"scope":"` + long + `","locale":"fr","entries":[]}`,
		"locale": `{"format":1,"scope":"public","locale":"` + long + `","entries":[]}`,
		"id":     head + `[{"id":"` + long + `","text":"T"}]}`,
		"source": head + `[{"id":"core.t.a","text":"T","source":"` + long + `"}]}`,
		"plural": head + `[{"id":"core.t.a","text":"T","plural":{"` + long + `":"T"}}]}`,
	} {
		_, err := ParsePackFile([]byte(in))
		if err == nil {
			t.Fatalf("%s: want an error", name)
		}
		if !strings.Contains(err.Error(), "…") || strings.Contains(err.Error(), strings.Repeat("é", 100)) {
			t.Errorf("%s: value not clipped: %.200s", name, err)
		}
	}
}

func TestLanguagePackRefusesHiddenRunes(t *testing.T) {
	for _, r := range []rune{0x202A, 0x202B, 0x202C, 0x202D, 0x202E, 0x2066, 0x2067, 0x2068, 0x2069, 0x200E, 0x200F, 0x061C,
		0x200B, 0x2060, 0xFEFF} {
		if err := ValidPackText("a" + string(r) + "b"); err == nil {
			t.Errorf("U+%04X: want it refused", r)
		}
	}
	for _, s := range []string{"a\u200cb", "a\u200db", "می\u200cخواهم"} {
		if err := ValidPackText(s); err != nil {
			t.Errorf("%q refused: %v", s, err)
		}
	}
	if err := ValidPackText("a b é \u0645"); err != nil {
		t.Errorf("plain and Arabic text refused: %v", err)
	}
}

func TestLanguagePackEnglishCatalogPassesPackRules(t *testing.T) {
	for _, e := range Public().Entries() {
		for _, text := range append([]string{e.Text}, mapValues(e.Plural)...) {
			if err := ValidPackText(text); err != nil {
				t.Errorf("%s: %v", e.ID, err)
			}
		}
	}
}

func mapValues(m map[string]string) []string {
	var out []string
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
