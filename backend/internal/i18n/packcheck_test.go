package i18n

import (
	"reflect"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func packFixture() *Catalog {
	return MustCatalog(
		Entry{ID: "core.t.plain", Text: "Hello {site}"},
		Entry{ID: "core.t.count", Text: "{n} items", Plural: map[string]string{"one": "{n} item"}},
	)
}

func packOf(locale string, entries ...PackEntry) *PackFile {
	return &PackFile{Format: FileFormat, Scope: ScopePublic, Locale: locale, Entries: entries}
}

func TestLanguagePackCheck(t *testing.T) {
	c := packFixture()
	plainHash := SourceHash(mustLookup(t, c, "core.t.plain"))
	frCount := PackEntry{ID: "core.t.count", Text: "C {n}", Plural: map[string]string{"one": "C1 {n}"}}
	plPlural := map[string]string{"one": "P1 {n}", "few": "P2 {n}", "many": "P5 {n}"}

	cases := map[string]struct {
		f        *PackFile
		catalog  *Catalog
		wantMiss []Missing
		wantOut  []string
		wantXtra []string
		wantTr   int
		wantPct  int
		inTexts  map[string]string
		notIn    []string
	}{
		"complete": {
			f:       packOf("fr", PackEntry{ID: "core.t.plain", Text: "T1 & {site}"}, frCount),
			catalog: c, wantTr: 2, wantPct: 100,
			inTexts: map[string]string{"core.t.plain": "T1 & {site}", "core.t.count:one": "C1 {n}", "core.t.count": "C {n}"},
		},
		"extra dropped": {
			f:       packOf("fr", PackEntry{ID: "core.t.plain", Text: "T {site}"}, frCount, PackEntry{ID: "core.t.zzz", Text: "Z"}),
			catalog: c, wantXtra: []string{"core.t.zzz"}, wantTr: 2, wantPct: 100,
			notIn: []string{"core.t.zzz"},
		},
		"wrong placeholder": {
			f:        packOf("fr", PackEntry{ID: "core.t.plain", Text: "T {other}"}, frCount),
			catalog:  c,
			wantMiss: []Missing{{ID: "core.t.plain", Reason: MissingPlaceholders}}, wantTr: 1, wantPct: 50,
			notIn: []string{"core.t.plain"},
		},
		"plural form missing for pl": {
			f: packOf("pl", PackEntry{ID: "core.t.plain", Text: "T {site}"},
				PackEntry{ID: "core.t.count", Text: "P {n}", Plural: map[string]string{"one": "P1 {n}", "many": "P5 {n}"}}),
			catalog:  c,
			wantMiss: []Missing{{ID: "core.t.count", Reason: MissingPluralForm, Form: "few"}}, wantTr: 1, wantPct: 50,
			notIn: []string{"core.t.count", "core.t.count:one", "core.t.count:many"},
		},
		"pl wrong placeholder in few": {
			f: packOf("pl", PackEntry{ID: "core.t.plain", Text: "T {site}"},
				PackEntry{ID: "core.t.count", Text: "P {n}", Plural: map[string]string{"one": "P1 {n}", "few": "P2 {x}", "many": "P5 {n}"}}),
			catalog:  c,
			wantMiss: []Missing{{ID: "core.t.count", Reason: MissingPlaceholders}}, wantTr: 1, wantPct: 50,
			notIn: []string{"core.t.count", "core.t.count:one", "core.t.count:few", "core.t.count:many"},
		},
		"pl other omits n": {
			f: packOf("pl", PackEntry{ID: "core.t.plain", Text: "T {site}"},
				PackEntry{ID: "core.t.count", Text: "P", Plural: plPlural}),
			catalog:  c,
			wantMiss: []Missing{{ID: "core.t.count", Reason: MissingPlaceholders}}, wantTr: 1, wantPct: 50,
			notIn: []string{"core.t.count", "core.t.count:few"},
		},
		"pl complete": {
			f: packOf("pl", PackEntry{ID: "core.t.plain", Text: "T {site}"},
				PackEntry{ID: "core.t.count", Text: "P {n}", Plural: plPlural}),
			catalog: c, wantTr: 2, wantPct: 100,
			inTexts: map[string]string{"core.t.count:few": "P2 {n}"},
		},
		"unused plural form ignored": {
			f: packOf("fr", PackEntry{ID: "core.t.plain", Text: "T {site}"},
				PackEntry{ID: "core.t.count", Text: "C {n}", Plural: map[string]string{"one": "C1 {n}", "few": "F {n}"}}),
			catalog: c, wantTr: 2, wantPct: 100,
			notIn: []string{"core.t.count:few"},
		},
		"empty text": {
			f:        packOf("fr", PackEntry{ID: "core.t.plain", Text: ""}, frCount),
			catalog:  c,
			wantMiss: []Missing{{ID: "core.t.plain", Reason: MissingUntranslated}}, wantTr: 1, wantPct: 50,
		},
		"plural on plain": {
			f:        packOf("fr", PackEntry{ID: "core.t.plain", Text: "T {site}", Plural: map[string]string{"one": "x"}}, frCount),
			catalog:  c,
			wantMiss: []Missing{{ID: "core.t.plain", Reason: MissingNotPlural}}, wantTr: 1, wantPct: 50,
		},
		"stale source still compiled": {
			f:       packOf("fr", PackEntry{ID: "core.t.plain", Text: "T {site}", Source: "0000000000000000"}, frCount),
			catalog: c, wantOut: []string{"core.t.plain"}, wantTr: 2, wantPct: 100,
			inTexts: map[string]string{"core.t.plain": "T {site}"},
		},
		"current source": {
			f:       packOf("fr", PackEntry{ID: "core.t.plain", Text: "T {site}", Source: plainHash}, frCount),
			catalog: c, wantTr: 2, wantPct: 100,
		},
		"nil catalog": {
			f: packOf("fr", PackEntry{ID: "core.t.plain", Text: "T"}), catalog: nil,
			wantXtra: []string{"core.t.plain"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := tc.catalog.CheckPack(tc.f)
			if !reflect.DeepEqual(r.Missing, tc.wantMiss) && (len(r.Missing) != 0 || len(tc.wantMiss) != 0) {
				t.Errorf("Missing = %v, want %v", r.Missing, tc.wantMiss)
			}
			if len(r.Outdated) != len(tc.wantOut) || (len(tc.wantOut) > 0 && !reflect.DeepEqual(r.Outdated, tc.wantOut)) {
				t.Errorf("Outdated = %v, want %v", r.Outdated, tc.wantOut)
			}
			if len(r.Extra) != len(tc.wantXtra) || (len(tc.wantXtra) > 0 && !reflect.DeepEqual(r.Extra, tc.wantXtra)) {
				t.Errorf("Extra = %v, want %v", r.Extra, tc.wantXtra)
			}
			if r.Translated != tc.wantTr || r.Percent() != tc.wantPct {
				t.Errorf("Translated %d Percent %d, want %d %d", r.Translated, r.Percent(), tc.wantTr, tc.wantPct)
			}
			if r.Available() != (tc.catalog != nil) {
				t.Errorf("Available = %v", r.Available())
			}
			for k, v := range tc.inTexts {
				if r.Texts[k] != v {
					t.Errorf("Texts[%q] = %q, want %q", k, r.Texts[k], v)
				}
			}
			for _, k := range tc.notIn {
				if _, ok := r.Texts[k]; ok {
					t.Errorf("Texts has %q, want it dropped", k)
				}
			}
		})
	}
}

func TestLanguagePackPercentRoundsDown(t *testing.T) {
	c := MustCatalog(Entry{ID: "core.t.a", Text: "A"}, Entry{ID: "core.t.b", Text: "B"}, Entry{ID: "core.t.c", Text: "C"})
	r := c.CheckPack(packOf("fr", PackEntry{ID: "core.t.a", Text: "1"}, PackEntry{ID: "core.t.b", Text: "2"}))
	if r.Percent() != 66 {
		t.Fatalf("Percent = %d, want 66", r.Percent())
	}
}

func TestLanguagePackPseudo(t *testing.T) {
	pf := PackFile{Format: FileFormat, Scope: ScopePublic, Locale: pseudoTag}
	eng := Public().Entries()
	for i, e := range pseudoFile(Public()).Entries {
		pf.Entries = append(pf.Entries, PackEntry{ID: e.ID, Text: e.Text, Plural: e.Plural, Source: SourceHash(eng[i])})
	}
	b, err := jsonx.Marshal(pf)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParsePackFile(b)
	if err != nil {
		t.Fatal(err)
	}
	r := Public().CheckPack(parsed)
	if r.Percent() != 100 || len(r.Missing) != 0 || len(r.Outdated) != 0 || len(r.Extra) != 0 {
		t.Fatalf("pseudo pack: %d%%, missing %v, outdated %v, extra %v", r.Percent(), r.Missing, r.Outdated, r.Extra)
	}
}

func mustLookup(t *testing.T, c *Catalog, id string) Entry {
	t.Helper()
	e, ok := c.Lookup(id)
	if !ok {
		t.Fatalf("no entry %s", id)
	}
	return e
}

func TestMissingNote(t *testing.T) {
	for _, tc := range []struct {
		m    Missing
		want string
	}{
		{Missing{Reason: MissingUntranslated}, ""},
		{Missing{Reason: MissingPlaceholders}, "placeholders"},
		{Missing{Reason: MissingNotPlural}, "not plural"},
		{Missing{Reason: MissingPluralForm, Form: "few"}, "plural: few"},
	} {
		if got := tc.m.Note(); got != tc.want {
			t.Errorf("%v.Note() = %q, want %q", tc.m, got, tc.want)
		}
	}
}
