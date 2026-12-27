package i18n

import (
	"slices"
	"testing"
)

func TestNewCatalogRefuses(t *testing.T) {
	cases := map[string]Entry{
		"bad id":          {ID: "Core", Text: "x"},
		"html":            {ID: "core.a", Text: "a<b"},
		"unknown form":    {ID: "core.a", Text: "{n} a", Plural: map[string]string{"several": "{n} as"}},
		"unknown holder":  {ID: "core.a", Text: "{n} a", Plural: map[string]string{"one": "{x} a"}},
		"empty text":      {ID: "core.a"},
		"bad plural text": {ID: "core.a", Text: "{n} a", Plural: map[string]string{"one": "a&b"}},
	}
	for name, e := range cases {
		if _, err := NewCatalog(e); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := NewCatalog(Entry{ID: "core.a", Text: "a"}, Entry{ID: "core.a", Text: "b"}); err == nil {
		t.Error("duplicate accepted")
	}
}

func TestCatalogAccessors(t *testing.T) {
	plural := map[string]string{"one": "{n} comment"}
	c := MustCatalog(
		Entry{ID: "core.b", Text: "B"},
		Entry{ID: "core.a", Text: "{n} comments", Plural: plural},
	)
	if got := c.IDs(); !slices.Equal(got, []string{"core.a", "core.b"}) || c.Len() != 2 {
		t.Errorf("IDs = %v, Len = %d", got, c.Len())
	}
	plural["one"] = "changed"
	if e, _ := c.Lookup("core.a"); e.Plural["one"] != "{n} comment" {
		t.Error("catalog shares the caller's plural map")
	}
	if _, ok := c.Lookup("core.zz"); ok {
		t.Error("unknown id found")
	}
	var nilCat *Catalog
	if _, ok := nilCat.Lookup("core.a"); ok || nilCat.IDs() != nil || nilCat.Len() != 0 {
		t.Error("nil catalog not empty")
	}
}

func TestKeyRoundTrip(t *testing.T) {
	for _, form := range []string{"other", "one", "few"} {
		id, f := SplitKey(Key("core.a.b", form))
		if id != "core.a.b" || f != form {
			t.Errorf("round trip %q -> %q %q", form, id, f)
		}
	}
	if Key("core.a", "") != "core.a" {
		t.Error("empty form is other")
	}
}

func TestCheckOverride(t *testing.T) {
	c := MustCatalog(
		Entry{ID: "core.x", Text: "Hello"},
		Entry{ID: "core.form.required", Text: "{label} is required"},
		Entry{ID: "core.count", Text: "{n} items", Plural: map[string]string{"one": "{n} item"}},
	)
	cases := []struct {
		key, text string
		ok        bool
	}{
		{"core.unknown", "[fr] x", false},
		{"core.x:few", "[fr] x", false},
		{"core.form.required", "[fr] required", false},
		{"core.form.required", "[fr] {label} {other}", false},
		{"core.x", "a&b", false},
		{"core.count:several", "[fr] x", false},
		{"core.form.required", "[fr] {label} is required", true},
		{"core.count:few", "[fr] few items", true},
		{"core.count", "[fr] items", false},
		{"core.count:one", "[fr] {n} item", true},
	}
	for _, tc := range cases {
		if err := c.CheckOverride(tc.key, tc.text); (err == nil) != tc.ok {
			t.Errorf("CheckOverride(%q,%q) = %v, want ok=%v", tc.key, tc.text, err, tc.ok)
		}
	}
}
