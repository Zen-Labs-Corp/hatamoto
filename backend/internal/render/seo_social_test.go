package render

import (
	"context"
	"testing"
	"time"

	"hatamoto.dev/core/internal/seo"
)

func metaValue(list []metaPair, key string) (string, bool) {
	for _, m := range list {
		if m.Key == key {
			return m.Content, true
		}
	}
	return "", false
}

func socialSettings(mut func(*seo.Social)) *seo.Settings {
	s := seo.Defaults()
	mut(&s.Social)
	return &s
}

func TestSocialHeadImagesAndCard(t *testing.T) {
	t.Parallel()
	site := func(s *seo.Social) { s.Image = "/site.png" }
	typed := func(s *seo.Social) {
		s.Image = "/site.png"
		s.Types = map[string]seo.SocialType{"doc": {Image: "/type.png"}}
	}
	summary := func(s *seo.Social) { s.Image = "/site.png"; s.Card = "summary" }
	cases := []struct {
		name     string
		page     PageMeta
		mut      func(*seo.Social)
		logo     string
		wantImg  string
		wantCard string
	}{
		{"site default is absolute and large (A1)", PageMeta{Name: "N"}, site, "", "https://x.io/site.png", "summary_large_image"},
		{"type default beats site default", PageMeta{Name: "N"}, typed, "", "https://x.io/type.png", "summary_large_image"},
		{"entry image beats type default, made absolute", PageMeta{Name: "N", OGImage: "/own.png"}, typed, "", "https://x.io/own.png", "summary_large_image"},
		{"absolute entry image kept", PageMeta{Name: "N", OGImage: "https://cdn.example/own.png"}, typed, "", "https://cdn.example/own.png", "summary_large_image"},
		{"entry image without social settings made absolute", PageMeta{Name: "N", OGImage: "/own.png"}, func(*seo.Social) {}, "", "https://x.io/own.png", "summary_large_image"},
		{"card summary forced", PageMeta{Name: "N"}, summary, "", "https://x.io/site.png", "summary"},
		{"no image no card upgrade", PageMeta{Name: "N"}, func(s *seo.Social) { s.SiteTags = true }, "", "", "summary"},
	}
	cases = append(cases, []struct {
		name     string
		page     PageMeta
		mut      func(*seo.Social)
		logo     string
		wantImg  string
		wantCard string
	}{
		{"logo is the last fallback, card stays summary", PageMeta{Name: "N"}, func(*seo.Social) {}, "/media/logo.png", "https://x.io/media/logo.png", "summary"},
		{"entry image beats logo", PageMeta{Name: "N", OGImage: "/own.png"}, func(*seo.Social) {}, "/media/logo.png", "https://x.io/own.png", "summary_large_image"},
		{"site image beats logo", PageMeta{Name: "N"}, site, "/media/logo.png", "https://x.io/site.png", "summary_large_image"},
		{"svg logo skipped", PageMeta{Name: "N"}, func(*seo.Social) {}, "/media/logo.SVG", "", "summary"},
		{"svg logo with query skipped", PageMeta{Name: "N"}, func(*seo.Social) {}, "/media/logo.svg?v=2", "", "summary"},
		{"script logo skipped", PageMeta{Name: "N"}, func(*seo.Social) {}, "javascript:alert(1)", "", "summary"},
		{"protocol-relative logo skipped", PageMeta{Name: "N"}, func(*seo.Social) {}, "//cdn.example/logo.png", "", "summary"},
		{"logo is encoded", PageMeta{Name: "N"}, func(*seo.Social) {}, "/media/my logo.png", "https://x.io/media/my%20logo.png", "summary"},
		{"https logo kept as is", PageMeta{Name: "N"}, func(*seo.Social) {}, "https://cdn.example/logo.png", "https://cdn.example/logo.png", "summary"},
		{"uppercase scheme logo kept", PageMeta{Name: "N"}, func(*seo.Social) {}, "HTTPS://cdn.example/logo.png", "HTTPS://cdn.example/logo.png", "summary"},
		{"data logo skipped", PageMeta{Name: "N"}, func(*seo.Social) {}, "data:image/png;base64,AAAA", "", "summary"},
		{"no logo", PageMeta{Name: "N"}, func(*seo.Social) {}, "", "", "summary"},
	}...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			v := seoView(tc.page, socialSettings(tc.mut))
			v.Site.LogoURL = tc.logo
			h := seoHead(v, false)
			img, _ := metaValue(h.OG, "og:image")
			if img != tc.wantImg {
				t.Errorf("og:image %q, want %q", img, tc.wantImg)
			}
			if tw, _ := metaValue(h.Twitter, "twitter:image"); tw != tc.wantImg {
				t.Errorf("twitter:image %q, want %q", tw, tc.wantImg)
			}
			if h.Twitter[0].Key != "twitter:card" || h.Twitter[0].Content != tc.wantCard {
				t.Errorf("card %v, want %s", h.Twitter[0], tc.wantCard)
			}
		})
	}
}

func TestSocialHeadTitleAndDescription(t *testing.T) {
	t.Parallel()
	set := socialSettings(func(s *seo.Social) {
		s.Types = map[string]seo.SocialType{"doc": {Title: "%title% %sep% Docs"}}
	})
	h := seoHead(seoView(PageMeta{Name: "Install", Title: "Install", Description: "meta"}, set), false)
	if h.Title != "Install | Site" {
		t.Fatalf("<title> must not change: %q", h.Title)
	}
	for _, k := range []string{"og:title"} {
		if got, _ := metaValue(h.OG, k); got != "Install | Docs" {
			t.Errorf("%s %q", k, got)
		}
	}
	if got, _ := metaValue(h.Twitter, "twitter:title"); got != "Install | Docs" {
		t.Errorf("twitter:title %q", got)
	}

	// With no social title, og:title is the final <title>, and is not doubled.
	def0 := seo.Defaults()
	for _, name := range []string{"Home", "Home | Site"} {
		v := seoView(PageMeta{Name: name, Title: name}, &def0)
		h := seoHead(v, false)
		if h.Title != "Home | Site" {
			t.Fatalf("<title> %q", h.Title)
		}
		if got, _ := metaValue(h.OG, "og:title"); got != h.Title {
			t.Errorf("og:title %q, want %q", got, h.Title)
		}
		if got, _ := metaValue(h.Twitter, "twitter:title"); got != h.Title {
			t.Errorf("twitter:title %q, want %q", got, h.Title)
		}
	}

	// A hand-written social title and description win (A3).
	page := PageMeta{Name: "Install", Title: "Install", Description: "meta", OGTitle: "Mine", OGDescription: "Mine too"}
	h = seoHead(seoView(page, set), false)
	if got, _ := metaValue(h.OG, "og:title"); got != "Mine" {
		t.Errorf("og:title %q", got)
	}
	if got, _ := metaValue(h.Twitter, "twitter:description"); got != "Mine too" {
		t.Errorf("twitter:description %q", got)
	}
	if got, _ := metaValue(h.OG, "og:description"); got != "Mine too" {
		t.Errorf("og:description %q", got)
	}

	// Hand-written text also applies with no saved social settings.
	def := seo.Defaults()
	h = seoHead(seoView(PageMeta{Name: "N", OGTitle: "Mine"}, &def), false)
	if got, _ := metaValue(h.OG, "og:title"); got != "Mine" {
		t.Errorf("og:title %q", got)
	}
}

func TestSocialHeadSiteTags(t *testing.T) {
	t.Parallel()
	on := socialSettings(func(s *seo.Social) { s.SiteTags = true })
	v := seoView(PageMeta{Name: "N"}, on)
	v.Kind, v.EntityID = KindHome, ""
	v.Site.Language = "en-US"
	h := seoHead(v, false)
	if got, _ := metaValue(h.OG, "og:site_name"); got != "Site" {
		t.Errorf("og:site_name %q", got)
	}
	if got, _ := metaValue(h.OG, "og:locale"); got != "en_US" {
		t.Errorf("og:locale %q", got)
	}
	v.Locale = "pt-BR"
	if got, _ := metaValue(seoHead(v, false).OG, "og:locale"); got != "pt_BR" {
		t.Errorf("og:locale %q", got)
	}

	off := socialSettings(func(s *seo.Social) { s.Articles = true })
	v = seoView(PageMeta{Name: "N"}, off)
	h = seoHead(v, false)
	for _, k := range []string{"og:site_name", "og:locale"} {
		if _, ok := metaValue(h.OG, k); ok {
			t.Errorf("%s emitted with the switch off", k)
		}
	}
}

func TestSocialHeadArticles(t *testing.T) {
	t.Parallel()
	pub := time.Date(2026, 3, 1, 10, 0, 0, 0, time.FixedZone("x", 3600))
	upd := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	on := socialSettings(func(s *seo.Social) { s.Articles = true; s.FBPage = "https://example.com/pg" })
	post := func(schema string, kind string, set *seo.Settings) *PageView {
		v := seoView(PageMeta{Name: "N"}, set)
		v.SchemaSlug, v.Kind = schema, kind
		v.Entity = &EntityView{PublishedAt: pub, UpdatedAt: upd}
		return v
	}

	h := seoHead(post("post", KindSingle, on), false)
	for k, want := range map[string]string{
		"og:type":                "article",
		"article:published_time": "2026-03-01T09:00:00Z",
		"article:modified_time":  "2026-03-02T10:00:00Z",
		"article:publisher":      "https://example.com/pg",
	} {
		if got, _ := metaValue(h.OG, k); got != want {
			t.Errorf("%s %q, want %q", k, got, want)
		}
	}

	// A doc stays a website; an archive of the post schema never becomes an article (A4).
	for _, v := range []*PageView{post("doc", KindSingle, on), post("post", KindArchive, on)} {
		h := seoHead(v, false)
		if got, _ := metaValue(h.OG, "og:type"); got != "website" {
			t.Errorf("%s/%s og:type %q", v.SchemaSlug, v.Kind, got)
		}
		if _, ok := metaValue(h.OG, "article:published_time"); ok {
			t.Errorf("%s/%s emitted article tags", v.SchemaSlug, v.Kind)
		}
	}

	// Switch off: no article tags on a post.
	h = seoHead(post("post", KindSingle, socialSettings(func(s *seo.Social) { s.FBPage = "https://example.com/pg" })), false)
	if got, _ := metaValue(h.OG, "og:type"); got != "website" {
		t.Errorf("og:type %q", got)
	}

	// A set OGType still wins.
	v := post("post", KindSingle, on)
	v.Page.OGType = "product"
	if got, _ := metaValue(seoHead(v, false).OG, "og:type"); got != "product" {
		t.Errorf("og:type %q", got)
	}

	// Falls back to the view times when the entity has none.
	v = post("post", KindSingle, on)
	v.Entity = nil
	v.PublishedAt = pub
	h = seoHead(v, false)
	if got, _ := metaValue(h.OG, "article:published_time"); got != "2026-03-01T09:00:00Z" {
		t.Errorf("published %q", got)
	}
	if _, ok := metaValue(h.OG, "article:modified_time"); ok {
		t.Error("zero modified time must be skipped")
	}
}

func TestSocialHeadOptionalIDsOnlyWhenFilled(t *testing.T) {
	t.Parallel()
	h := seoHead(seoView(PageMeta{Name: "N"}, socialSettings(func(s *seo.Social) { s.SiteTags = true })), false)
	if _, ok := metaValue(h.OG, "fb:app_id"); ok {
		t.Error("fb:app_id without a value")
	}
	if _, ok := metaValue(h.Twitter, "twitter:site"); ok {
		t.Error("twitter:site without a value")
	}
	h = seoHead(seoView(PageMeta{Name: "N"}, socialSettings(func(s *seo.Social) { s.FBAppID = "42"; s.TwitterSite = "@me" })), false)
	if got, _ := metaValue(h.OG, "fb:app_id"); got != "42" {
		t.Errorf("fb:app_id %q", got)
	}
	if got, _ := metaValue(h.Twitter, "twitter:site"); got != "@me" {
		t.Errorf("twitter:site %q", got)
	}
}

func TestEncodeURIRef(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"https://example.test/a b.png":      "https://example.test/a%20b.png",
		"https://example.test/café.png":     "https://example.test/caf%C3%A9.png",
		"https://example.test/a%20b.png":    "https://example.test/a%20b.png",
		"/x.png?a=b&c=d#x":                  "/x.png?a=b&c=d#x",
		"/100%zz.png":                       "/100%25zz.png",
		"/end%2":                            "/end%252",
		"https://example.test/img/logo.png": "https://example.test/img/logo.png",
		"":                                  "",
	} {
		if got := encodeURIRef(in); got != want {
			t.Errorf("encodeURIRef(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPluginHeadTagsReplaceCoreDefaults(t *testing.T) {
	t.Parallel()
	robots := HeadTag{Kind: "meta", Attrs: map[string]string{"name": "robots", "content": "noindex"}}
	image := HeadTag{Kind: "meta", Attrs: map[string]string{"property": "og:image", "content": "https://x.io/p.png"}}

	build := func(page PageMeta, set *seo.Settings, tags ...HeadTag) headView {
		v := seoView(page, set)
		v.Site.LogoURL = "/media/logo.png"
		return buildHeadView(context.Background(), v, hostileFilter(tags...))
	}
	set := seo.Defaults()

	h := build(PageMeta{Name: "N"}, &set, robots, image)
	if h.Robots != "" {
		t.Errorf("default robots %q printed next to a plugin robots tag", h.Robots)
	}
	if _, ok := metaValue(h.OG, "og:image"); ok {
		t.Error("logo og:image printed next to a plugin og:image")
	}
	if _, ok := metaValue(h.Twitter, "twitter:image"); ok {
		t.Error("logo twitter:image printed next to a plugin og:image")
	}

	h = build(PageMeta{Name: "N"}, &set)
	if h.Robots == "" {
		t.Error("default robots missing without a plugin tag")
	}
	if img, _ := metaValue(h.OG, "og:image"); img != "https://x.io/media/logo.png" {
		t.Errorf("logo og:image %q without a plugin tag", img)
	}

	// An entry value, a site value and an entry image stay.
	h = build(PageMeta{Name: "N", RobotsRaw: "nofollow", OGImage: "/own.png"}, &set, robots, image)
	if h.Robots == "" {
		t.Error("entry robots dropped")
	}
	if img, _ := metaValue(h.OG, "og:image"); img != "https://x.io/own.png" {
		t.Errorf("entry og:image %q", img)
	}
	site := seo.Defaults()
	ms := 40
	site.Robots.MaxSnippet = &ms
	if h := build(PageMeta{Name: "N"}, &site, robots); h.Robots == "" {
		t.Error("site robots dropped")
	}
}
