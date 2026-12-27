package render

import "testing"

func TestSiteDir(t *testing.T) {
	for _, tc := range []struct{ lang, want string }{
		{"", "ltr"}, {"en", "ltr"}, {"fr-FR", "ltr"}, {"nl", "ltr"},
		{"ar", "rtl"}, {"ar", "rtl"}, {"es-MX", "ltr"}, {"ar", "rtl"},
	} {
		if got := siteDir(tc.lang); got != tc.want {
			t.Errorf("siteDir(%q) = %q, want %q", tc.lang, got, tc.want)
		}
	}
}

func TestSiteDirAllocs(t *testing.T) {
	for _, lang := range []string{"en", ""} {
		if n := testing.AllocsPerRun(100, func() { siteDir(lang) }); n != 0 {
			t.Errorf("siteDir(%q) allocs = %v, want 0", lang, n)
		}
	}
	siteDir("ar")
	if n := testing.AllocsPerRun(100, func() { siteDir("ar") }); n != 0 {
		t.Errorf("repeated siteDir(ar) allocs = %v, want 0", n)
	}
}

func TestSiteDirInSection(t *testing.T) {
	c := bandEngine(t).current()
	for _, tc := range []struct{ lang, want string }{{"ar", "rtl"}, {"en", "ltr"}} {
		v := bandView()
		v.Site.Language = tc.lang
		p, ok := prepareBlock(c, v, Section{ID: "b1", Type: "band", Content: map[string]any{"x": "y"}}, true, nil)
		if !ok {
			t.Fatalf("%s: section not prepared", tc.lang)
		}
		if p.Page.Site.Dir != tc.want {
			t.Errorf("%s: Page.Site.Dir = %q, want %q", tc.lang, p.Page.Site.Dir, tc.want)
		}
	}
	v := bandView()
	v.Site.Language = "ar"
	renderToString(t, bandEngine(t), v)
	if v.Site.Dir != "rtl" {
		t.Errorf("after render Site.Dir = %q, want rtl", v.Site.Dir)
	}
}
