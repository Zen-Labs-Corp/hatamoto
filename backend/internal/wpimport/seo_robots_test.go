package wpimport

import (
	"testing"

	"hatamoto.dev/core/internal/seo"
)

// A page the owner set to "nofollow" (with or without noindex) keeps it.
func TestSEONoFollowSources(t *testing.T) {
	t.Parallel()
	site, it := Site{Title: "Old Site"}, Item{Title: "Thanks"}
	for _, tt := range []struct {
		name string
		got  SEO
		idx  bool
	}{
		{"head", ParseHead(`<head><meta name="robots" content="nofollow, noindex"/></head>`, "rankmath"), true},
		// Rank Math's tag, then a second SEO plugin's for the same page.
		{"head with two robots tags", ParseHead(`<head><meta name="robots" content="nofollow, noindex"/>
<meta name="robots" content="follow, noindex"></head>`, "rankmath"), true},
		{"head follow only", ParseHead(`<head><meta name="robots" content="index, nofollow"/></head>`, "aioseo"), false},
		{"yoast rest", seoFromYoast(&yoastHead{Title: "T", Robots: struct {
			Index  string `json:"index"`
			Follow string `json:"follow"`
		}{Index: "noindex", Follow: "nofollow"}}), true},
		{"yoast meta", seoFromMeta(map[string]string{"_yoast_wpseo_meta-robots-nofollow": "1"}, site, it), false},
		{"rank math meta", seoFromMeta(map[string]string{"rank_math_robots": `a:2:{i:0;s:7:"noindex";i:1;s:8:"nofollow";}`}, site, it), true},
		{"seopress meta", seoFromMeta(map[string]string{"_seopress_robots_follow": "yes"}, site, it), false},
		{"tsf meta", seoFromMeta(map[string]string{"_genesis_nofollow": "1", "_genesis_noindex": "1"}, site, it), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if !tt.got.NoFollow || tt.got.NoIndex != tt.idx {
				t.Fatalf("NoFollow=%v NoIndex=%v, want true and %v", tt.got.NoFollow, tt.got.NoIndex, tt.idx)
			}
		})
	}
	if s := ParseHead(`<head><meta name="robots" content="index, follow, max-image-preview:large"/></head>`, "rankmath"); s.NoFollow {
		t.Error("a followed page is read as nofollow")
	}
}

// The robots defaults the SEO plugins print on every indexed page come
// across as the site's robots defaults.
func TestSEOLiveRobotsDefaults(t *testing.T) {
	t.Parallel()
	h := parseHeadSettings([]byte(`<html><head><meta name="robots" content="index, follow, max-snippet:-1, max-video-preview:-1, max-image-preview:large"/></head></html>`))
	if h.Robots == "" {
		t.Fatal("robots meta not read")
	}
	plan := buildSEOPlan(nil, &seoLive{HomeRobots: h.Robots, Noindex: map[string]bool{}}, func(string) (string, bool) { return "", false }, "")
	s := seo.Defaults()
	for _, f := range plan.Fields {
		f.Apply(&s)
	}
	if s.Robots.MaxImagePreview != "large" || s.Robots.MaxSnippet == nil || *s.Robots.MaxSnippet != -1 {
		t.Fatalf("robots = %+v", s.Robots)
	}
	if got := seo.ComposeRobots(seo.Directives{}, &s.Robots, false); got != "index,follow,max-snippet:-1,max-image-preview:large" {
		t.Errorf("an imported page prints %q", got)
	}
	// A site that discourages search engines keeps none of it.
	plan = buildSEOPlan(nil, &seoLive{HomeRobots: h.Robots, Discouraged: true, Noindex: map[string]bool{}}, func(string) (string, bool) { return "", false }, "")
	for _, f := range plan.Fields {
		if f.Key == "robots.max_image_preview" || f.Key == "robots.max_snippet" {
			t.Errorf("discouraged site: %s imported", f.Key)
		}
	}
}
