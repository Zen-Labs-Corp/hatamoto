package wpimport

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// The fixtures are the plugins' own exports (All in One SEO 5.0.6.2 Tools >
// Import/Export > Export Settings, SEOPress 10.5.1 Tools > Settings > Export)
// of a test site, with the host replaced and a licence key added.

func TestSEOFileAIOSEOExport(t *testing.T) {
	f, err := parseSEOFixture(t, "aioseo-settings.json")
	if err != nil {
		t.Fatal(err)
	}
	if f.Plugin != "aioseo" {
		t.Fatalf("plugin = %q, want aioseo", f.Plugin)
	}
	want := map[string]any{
		"separator":           "•",
		"home_title":          "#site_title #separator_sa Lawns and hedges #1 on the north side",
		"twitter":             "https://x.com/examplegc",
		"twitter_card":        "summary_large_image",
		"fb_page":             "https://www.facebook.com/example.example",
		"og_image":            "https://example.com/wp-content/uploads/2026/12/og-default.jpg",
		"verify_google":       "example-google-code-123",
		"org_name":            "Example Garden Care Pty Ltd",
		"org_logo":            "https://example.com/wp-content/uploads/2026/12/logo-square.png",
		"pt_page_description": "#post_content",
	}
	for k, v := range want {
		if f.Values[k] != v {
			t.Errorf("%s = %#v, want %#v", k, f.Values[k], v)
		}
	}
	if got := fmt.Sprint(f.Values["tax_post_tag_robots"]); got != "[noindex]" {
		t.Errorf("tag robots = %s, want [noindex] (Show in Search Results off)", got)
	}
	if got := fmt.Sprint(f.Values["pt_page_robots"]); got != "[nofollow]" {
		t.Errorf("page robots = %s", got)
	}
	for _, k := range []string{"pt_post_robots", "date_robots", "author_robots", "robots_global"} {
		if v, ok := f.Values[k]; ok {
			t.Errorf("%s = %#v: a plugin default must not be read as a choice", k, v)
		}
	}
	rt, _ := f.Values["robots_txt"].(string)
	if rt != "User-agent: *\nDisallow: /quote-tool/\nDisallow: /*?filter=\nUser-agent: GPTBot\nDisallow: /private-gallery/\n" {
		t.Errorf("robots_txt = %q", rt)
	}
	noSecrets(t, f)
}

func TestSEOFileSEOPressExport(t *testing.T) {
	f, err := parseSEOFixture(t, "seopress-settings.json")
	if err != nil {
		t.Fatal(err)
	}
	if f.Plugin != "seopress" {
		t.Fatalf("plugin = %q, want seopress", f.Plugin)
	}
	want := map[string]any{
		"separator":          "&bull;",
		"home_title":         "%%sitetitle%% %%sep%% Lawns and hedges on the north side",
		"pt_post_title":      "%%post_title%% %%sep%% Garden Tips %%sep%% %%sitetitle%%",
		"tax_category_title": "%%_category_title%% %%current_pagination%% %%sep%% %%sitetitle%%",
		"notfound_title":     "404 - Page not found %%sep%% %%sitetitle%%",
		"twitter":            "@examplegc",
		"twitter_card":       "summary_large_image",
		"og_tags":            true,
		"og_image":           "https://example.com/wp-content/uploads/2026/12/og-default.jpg",
		"verify_google":      "example-google-code-123",
		"org_name":           "Example Garden Care Pty Ltd",
	}
	for k, v := range want {
		if f.Values[k] != v {
			t.Errorf("%s = %#v, want %#v", k, f.Values[k], v)
		}
	}
	if got := fmt.Sprint(f.Values["tax_post_tag_robots"]); got != "[noindex]" {
		t.Errorf("tag robots = %s", got)
	}
	if _, ok := f.Values["date_robots"]; ok {
		t.Error("SEOPress keeps date archives out by default: not an owner choice")
	}
	noSecrets(t, f)
}

// A module switched off in SEOPress printed nothing, so its values are not read.
func TestSEOFileSEOPressModuleOff(t *testing.T) {
	in := `{"seopress_toggle":{"toggle-titles":"0","toggle-social":"1"},
	"seopress_titles_option_name":{"seopress_titles_sep":"|","seopress_titles_home_site_title":"%%sitetitle%%"},
	"seopress_social_option_name":{"seopress_social_accounts_twitter":"@example"}}`
	f, err := ParseSEOFile(strings.NewReader(in))
	if err != nil || f.Plugin != "seopress" {
		t.Fatalf("%v %+v", err, f)
	}
	if _, ok := f.Values["separator"]; ok {
		t.Errorf("titles module off, values = %v", f.Values)
	}
	if f.Values["twitter"] != "@example" {
		t.Errorf("twitter = %v", f.Values["twitter"])
	}
}

// All in One SEO keeps a "sitemap" object under "settings" like the Rank Math
// wrapper some tools write; it must not be read as Rank Math.
func TestSEOFileAIOSEONotRankMath(t *testing.T) {
	in := `{"settings":{"sitemap":{"general":{"enable":true}},"searchAppearance":{"global":{"separator":"-"}}}}`
	f, err := ParseSEOFile(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if f.Plugin != "aioseo" || f.Values["separator"] != "-" {
		t.Errorf("plugin %q values %v", f.Plugin, f.Values)
	}
	if _, err := ParseSEOFile(strings.NewReader(`{"seopress_activated":"yes"}`)); !errors.Is(err, ErrSEOFileFormat) {
		t.Errorf("a SEOPress file without settings: %v", err)
	}
}

func noSecrets(t *testing.T, f *SEOFile) {
	t.Helper()
	for k, v := range f.Values {
		s := fmt.Sprint(v)
		if strings.Contains(s, "secret") || strings.Contains(s, "0123456789abcdef") {
			t.Errorf("%s keeps a secret from the file: %q", k, s)
		}
	}
}

func TestSEOMapAIOSEO(t *testing.T) {
	f, err := parseSEOFixture(t, "aioseo-settings.json")
	if err != nil {
		t.Fatal(err)
	}
	p := buildSEOPlan(f, nil, testSchemaOf, "")
	s := applyPlan(t, p)
	if p.Plugin != "aioseo" {
		t.Errorf("plugin = %q", p.Plugin)
	}
	if s.Separator != "•" || s.Home != "%sitename% %sep% Lawns and hedges #1 on the north side" {
		t.Errorf("separator %q home %q", s.Separator, s.Home)
	}
	if s.Types["post"].Title != "%title% %sep% %sitename%" || s.Types["post"].Description != "%excerpt%" ||
		s.Types["page"].Title != "%title% %sep% %sitename%" || s.Types["page"].Description != "%excerpt%" {
		t.Errorf("types = %+v", s.Types)
	}
	if s.Taxonomy["category"] != "%term% %sep% %sitename%" || s.Archives.Author != "%author% %sep% %sitename%" ||
		s.Archives.Date != "%date% %sep% %sitename%" || s.Archives.Search != "%searchphrase% %sep% %sitename%" {
		t.Errorf("taxonomy %v archives %+v", s.Taxonomy, s.Archives)
	}
	if !s.Index.NoIndexTaxonomy["tag"] || s.Index.NoIndexTaxonomy["category"] || s.Index.NoIndexAuthor || len(s.Index.NoIndexTypes) != 0 {
		t.Errorf("index = %+v", s.Index)
	}
	if s.Social.TwitterSite != "@examplegc" || s.Social.Card != "large" || s.Social.FBPage != "https://www.facebook.com/example.example" ||
		s.Social.Image != "https://example.com/wp-content/uploads/2026/12/og-default.jpg" || !s.Social.SiteTags {
		t.Errorf("social = %+v", s.Social)
	}
	if s.Verification.Google != "example-google-code-123" {
		t.Errorf("verification = %+v", s.Verification)
	}
	if strings.Join(s.Robots.ExtraLines, "; ") != "User-agent: *; Disallow: /quote-tool/; Disallow: /*?filter=; User-agent: GPTBot; Disallow: /private-gallery/" {
		t.Errorf("robots = %q", s.Robots.ExtraLines)
	}
	for _, want := range []string{"#custom_field-subtitle in Title template: post", "nofollow settings", "#post_content in Description template: page is approximated"} {
		if !anyHas(append(p.NotMapped, p.Notes...), want) {
			t.Errorf("missing %q in %v %v", want, p.NotMapped, p.Notes)
		}
	}
	for _, unwanted := range []string{"date archives", "#1", "#separator_sa"} {
		if anyHas(p.NotMapped, unwanted) {
			t.Errorf("%q listed: %v", unwanted, p.NotMapped)
		}
	}
}

func TestSEOMapSEOPress(t *testing.T) {
	f, err := parseSEOFixture(t, "seopress-settings.json")
	if err != nil {
		t.Fatal(err)
	}
	p := buildSEOPlan(f, nil, testSchemaOf, "")
	s := applyPlan(t, p)
	if s.Separator != "•" || s.Home != "%sitename% %sep% Lawns and hedges on the north side" {
		t.Errorf("separator %q home %q", s.Separator, s.Home)
	}
	if s.Types["post"].Title != "%title% %sep% Garden Tips %sep% %sitename%" || s.Types["post"].Description != "%excerpt%" ||
		s.Types["page"].Title != "%title% %sep% %sitename%" {
		t.Errorf("types = %+v", s.Types)
	}
	if s.Taxonomy["category"] != "%term% %page% %sep% %sitename%" || s.Taxonomy["tag"] != "%term% %page% %sep% %sitename%" {
		t.Errorf("taxonomy = %v", s.Taxonomy)
	}
	if s.Archives.Author != "%author% %sep% %sitename%" || s.Archives.Search != "%searchphrase% %sep% %sitename%" ||
		s.Archives.NotFound != "404 - Page not found %sep% %sitename%" {
		t.Errorf("archives = %+v", s.Archives)
	}
	// SEOPress's own defaults that Hatamoto can show are kept as they were.
	if !s.Index.NoIndexTaxonomy["tag"] || !s.Index.NoIndexAuthor {
		t.Errorf("index = %+v", s.Index)
	}
	if s.Social.TwitterSite != "@examplegc" || s.Social.Card != "large" || !s.Social.SiteTags ||
		s.Social.Image != "https://example.com/wp-content/uploads/2026/12/og-default.jpg" {
		t.Errorf("social = %+v", s.Social)
	}
	if s.Verification.Google != "example-google-code-123" {
		t.Errorf("verification = %+v", s.Verification)
	}
	if anyHas(p.NotMapped, "date archives") || anyHas(p.NotMapped, "IndexNow") {
		t.Errorf("plugin defaults listed as not mapped: %v", p.NotMapped)
	}
}
