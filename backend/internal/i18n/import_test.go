package i18n

import (
	"slices"
	"strings"
	"testing"
)

var importCat = MustCatalog(
	Entry{ID: "core.test.hello", Text: "Hello"},
	Entry{ID: "core.test.greet", Text: "Hello {name}"},
	Entry{ID: "core.test.items", Text: "{n} items", Plural: map[string]string{"one": "{n} item"}},
)

func importFile(entries ...Entry) *File {
	return &File{Format: FileFormat, Scope: ScopePublic, Locale: "fr", Entries: entries}
}

func TestImportRows(t *testing.T) {
	hello := Entry{ID: "core.test.hello", Text: "[fr] Hello"}
	cases := []struct {
		name        string
		entries     []Entry
		wantRows    int
		wantSkipped int
		wantErr     []string // one substring per expected error, in order
	}{
		{"good", []Entry{hello, {ID: "core.test.greet", Text: "[fr] Hello {name}"}}, 2, 0, nil},
		{"unknown id", []Entry{{ID: "core.test.nope", Text: "x"}}, 0, 0, []string{"core.test.nope"}},
		{"dropped placeholder", []Entry{{ID: "core.test.greet", Text: "[fr] Hello"}}, 0, 0, []string{"name"}},
		{"added placeholder", []Entry{{ID: "core.test.greet", Text: "[fr] Hello {name} {other}"}}, 0, 0, []string{"other"}},
		{"duplicate", []Entry{hello, hello}, 1, 0, []string{"duplicate id"}},
		{"plural on plain", []Entry{{ID: "core.test.hello", Text: "[fr] Hello", Plural: map[string]string{"one": "[fr] One"}}}, 1, 0, []string{"not a plural string"}},
		{"markup", []Entry{{ID: "core.test.hello", Text: "<b>"}}, 0, 0, []string{"core.test.hello"}},
		{"skipped", []Entry{{ID: "core.test.hello", Text: ""}, {ID: "core.test.greet", Text: "Hello {name}"}}, 0, 2, nil},
		{"plural few", []Entry{{ID: "core.test.items", Text: "[pl] {n} items", Plural: map[string]string{"one": "[pl] {n} item", "few": "[pl] {n} few"}}}, 3, 0, nil},
		{"plural same as English", []Entry{{ID: "core.test.items", Text: "[pl] {n} items", Plural: map[string]string{"one": "{n} item"}}}, 1, 1, nil},
		{"errors in entry order", []Entry{{ID: "core.test.zzz", Text: "x"}, {ID: "core.test.aaa", Text: "x"}}, 0, 0, []string{"zzz", "aaa"}},
		{"plural other", []Entry{{ID: "core.test.items", Text: "[pl] {n} items", Plural: map[string]string{"other": "[pl] {n} overwritten"}}}, 1, 0, []string{`core.test.items: plural key "other"`}},
		{"plural unknown key", []Entry{{ID: "core.test.items", Text: "[pl] {n} items", Plural: map[string]string{"several": "[pl] {n} x"}}}, 1, 0, []string{`core.test.items: plural key "several"`}},
	}
	for _, tc := range cases {
		rows, skipped, errs := importCat.ImportRows(importFile(tc.entries...))
		if len(errs) != len(tc.wantErr) {
			t.Errorf("%s: errs = %v, want %d", tc.name, errs, len(tc.wantErr))
			continue
		}
		for i, w := range tc.wantErr {
			if !strings.Contains(errs[i].Error(), w) {
				t.Errorf("%s: err %d = %v, want containing %q", tc.name, i, errs[i], w)
			}
		}
		if len(rows) != tc.wantRows || skipped != tc.wantSkipped {
			t.Errorf("%s: rows = %v (want %d), skipped = %d (want %d)", tc.name, rows, tc.wantRows, skipped, tc.wantSkipped)
		}
	}
	rows, _, _ := importCat.ImportRows(importFile(cases[8].entries...))
	if rows["core.test.items"] != "[pl] {n} items" || rows["core.test.items:few"] != "[pl] {n} few" {
		t.Errorf("plural keys: %v", rows)
	}
	var keys []string
	for k := range rows {
		keys = append(keys, k)
	}
	if slices.Sort(keys); !slices.Equal(keys, []string{"core.test.items", "core.test.items:few", "core.test.items:one"}) {
		t.Errorf("keys = %v", keys)
	}
}
