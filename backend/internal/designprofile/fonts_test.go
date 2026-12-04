package designprofile

import "testing"

func TestNearestFont(t *testing.T) {
	for _, c := range []struct {
		stack, provider string
		want            FontMatch
	}{
		{"Inter", "", FontMatch{Slug: "inter", Exact: true, From: "Inter"}},
		{`"Proxima Nova", sans-serif`, "adobe", FontMatch{Slug: "montserrat", NonFree: true, From: "Proxima Nova"}},
		{"Georgia, serif", "", FontMatch{Slug: "merriweather", From: "Georgia"}},
		{`'Merriweather'`, "", FontMatch{Slug: "merriweather", Exact: true, From: "Merriweather"}},
		{"", "", FontMatch{Slug: "system", Exact: false}},
		{"Source Sans Pro", "google", FontMatch{Slug: "source-sans-3", From: "Source Sans Pro"}},
		{"Helvetica Neue, Arial", "", FontMatch{Slug: "system", NonFree: true, From: "Helvetica Neue"}},
		{"Brand Script, serif", "", FontMatch{Slug: "merriweather", From: "Brand Script"}},
		{"Brand Sans, sans-serif", "", FontMatch{Slug: "system", From: "Brand Sans"}},
		{"Totally Unknown", "adobe", FontMatch{Slug: "system", NonFree: true, From: "Totally Unknown"}},
		{"-apple-system, BlinkMacSystemFont", "", FontMatch{Slug: "system", From: "-apple-system"}},
	} {
		if got := NearestFont(c.stack, c.provider); got != c.want {
			t.Errorf("NearestFont(%q,%q) = %+v, want %+v", c.stack, c.provider, got, c.want)
		}
	}
}

func TestEveryContractFontIsReachable(t *testing.T) {
	reached := map[string]bool{}
	for _, slug := range fontTable {
		reached[slug] = true
	}
	for _, slug := range ContractFonts {
		if !reached[slug] {
			t.Errorf("no family maps to %q", slug)
		}
	}
	for family, slug := range fontTable {
		ok := false
		for _, s := range ContractFonts {
			ok = ok || s == slug
		}
		if !ok {
			t.Errorf("%q maps to %q, which is not a contract font", family, slug)
		}
	}
}
