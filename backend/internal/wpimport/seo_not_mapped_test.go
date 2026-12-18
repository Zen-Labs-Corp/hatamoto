package wpimport

import (
	"context"
	"strings"
	"testing"
)

// The settings exports of a fresh Rank Math 1.0.285 and Yoast SEO 29.1 hold
// options the owner never touched: Rank Math's Local SEO defaults and the
// Redirections module's default code, Yoast's IndexNow switch and both
// plugins' noindex on date archives. Not mapped must not list them as if
// something was lost.
func TestSEONotMappedSkipsPluginDefaults(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"rankmath-1.0.285-export.json", "yoast-29.1-export.txt"} {
		f, err := parseSEOFixture(t, name)
		if err != nil {
			t.Fatal(err)
		}
		p := buildSEOPlan(f, nil, testSchemaOf, "")
		for _, n := range p.NotMapped {
			for _, bad := range []string{"Local SEO", "IndexNow", "date archives", "404 pages", "Redirections"} {
				if strings.Contains(n, bad) {
					t.Errorf("%s: not mapped lists %q", name, n)
				}
			}
		}
	}
}

// Local SEO the owner filled in is still listed.
func TestSEONotMappedKeepsOwnerLocalSEO(t *testing.T) {
	t.Parallel()
	for name, vals := range map[string]map[string]any{
		"phone":         {"phone_numbers": []any{map[string]any{"type": "customer support", "number": "02 9000 0000"}}},
		"business type": {"local_business_type": "LandscapingBusiness"},
		"hours":         {"opening_hours": []any{map[string]any{"day": "Monday", "time": "07:00-15:00"}}},
		"address":       {"local_address": map[string]any{"streetAddress": "1 Example Lane"}},
	} {
		p := buildSEOPlan(&SEOFile{Plugin: "rankmath", Values: vals}, nil, testSchemaOf, "")
		if !anyHas(p.NotMapped, "Local SEO") {
			t.Errorf("%s: Local SEO not listed: %v", name, p.NotMapped)
		}
	}
}

// Rank Math's settings export also carries its redirect rules, which are
// imported only from the redirects file: the owner is told to add it.
func TestSEONotMappedRedirectRulesInTheSettingsFile(t *testing.T) {
	f, err := parseSEOFixture(t, "rankmath-1.0.285-export.json")
	if err != nil {
		t.Fatal(err)
	}
	if f.RedirectRules != 2 {
		t.Fatalf("redirect rules = %d, want 2", f.RedirectRules)
	}
	// The phase only needs the count here (no settings to write).
	f = &SEOFile{Plugin: "rankmath", Values: map[string]any{}, RedirectRules: f.RedirectRules}
	r := seoTestRunner(t, "http://127.0.0.1:1", Options{NoSEOLive: true, SEOFile: f})
	if err := r.importSEO(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !anyHas(r.res.SEO.NotMapped, "the settings file holds 2 redirect rules") {
		t.Errorf("not mapped = %v", r.res.SEO.NotMapped)
	}
	r = seoTestRunner(t, "http://127.0.0.1:1", Options{NoSEOLive: true, SEOFile: f, RedirectsFile: &RedirectsFile{}})
	if err := r.importSEO(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r.res.SEO != nil && anyHas(r.res.SEO.NotMapped, "redirect rules") {
		t.Errorf("redirects file given, still listed: %v", r.res.SEO.NotMapped)
	}
}
