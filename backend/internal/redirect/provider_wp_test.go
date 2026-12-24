package redirect

import (
	"context"
	"testing"
)

func TestWPPatterns(t *testing.T) {
	cases := map[string]string{
		"/page/2":                     "/blog",
		"/2020/05/hello-world":        "/blog/hello-world",
		"/2020/05/17/hello-world":     "/blog/hello-world",
		"/feed":                       "/feed.xml",
		"/feed/rss2":                  "/feed.xml",
		"/feed/atom/":                 "/atom.xml",
		"/comments/feed":              "/blog",
		"/wp-json/wp/v2/posts":        "/blog",
		"/wp-admin":                   "/blog",
		"/wp-content/uploads/a/b.jpg": "/blog",
		"/wp-login.php":               "/blog",
	}
	p := NewWPPatternsProvider(nil)
	for path, want := range cases {
		m, _ := p.Resolve(context.Background(), path)
		if m == nil || m.Target != want || m.Status != 301 {
			t.Errorf("%s: got %+v, want %s", path, m, want)
		}
	}
}

// Taxonomy archives are native routes, so the provider leaves them to the
// router.
func TestWPPatternsLeaveNativeRoutes(t *testing.T) {
	p := NewWPPatternsProvider(nil)
	for _, path := range []string{"/author/jane", "/category/news", "/tag/go", "/category/news/sub", "/blog/older-post"} {
		if m, _ := p.Resolve(context.Background(), path); m != nil {
			t.Errorf("%s: native route, got %+v", path, m)
		}
	}
}

// Targets follow the site's post archive and post URL.
func TestWPPatternsUseConfiguredTargets(t *testing.T) {
	p := NewWPPatternsProvider(nil).WithTargets(func(context.Context) PostTargets {
		return PostTargets{Archive: "/post", Post: func(s string) string { return "/post/" + s }}
	})
	for path, want := range map[string]string{"/2020/05/old-post": "/post/old-post", "/feed": "/feed.xml", "/comments/feed": "/post"} {
		if m, _ := p.Resolve(context.Background(), path); m == nil || m.Target != want {
			t.Errorf("%s: got %+v, want %s", path, m, want)
		}
	}
}

func TestWPPatternsDeclineSiteSpecificPaths(t *testing.T) {
	p := NewWPPatternsProvider(nil)
	for _, path := range []string{"/", "/about-us", "/seo/audit", "/industries/dental", "/technologies", "/2020", "/page/x"} {
		if m, _ := p.Resolve(context.Background(), path); m != nil {
			t.Errorf("%s: expected decline (site-specific rules live in the DB), got %+v", path, m)
		}
	}
}

// Without a page that lists the posts there is nowhere to send these to.
func TestWPPatternsWithoutPostArchive(t *testing.T) {
	p := NewWPPatternsProvider(nil).WithTargets(func(context.Context) PostTargets {
		return PostTargets{Post: func(s string) string { return "/" + s }}
	})
	for _, path := range []string{"/page/2", "/comments/feed", "/wp-content/x"} {
		if m, _ := p.Resolve(context.Background(), path); m != nil {
			t.Errorf("%s: got %+v, want no redirect", path, m)
		}
	}
	if m, _ := p.Resolve(context.Background(), "/2020/05/old-post"); m == nil || m.Target != "/old-post" {
		t.Errorf("a dated post address: got %+v, want /old-post", m)
	}
}

func TestWPPatternsGatedBySetting(t *testing.T) {
	off := NewWPPatternsProvider(func(context.Context) bool { return false })
	if m, _ := off.Resolve(context.Background(), "/feed"); m != nil {
		t.Errorf("disabled provider matched: %+v", m)
	}
	on := NewWPPatternsProvider(func(context.Context) bool { return true })
	if m, _ := on.Resolve(context.Background(), "/feed"); m == nil {
		t.Error("enabled provider declined /feed")
	}
}

// WordPress month and day archives go to the post archive: Hatamoto has no
// date archives. A day archive is not a post called "17".
func TestWPPatternsDateArchives(t *testing.T) {
	p := NewWPPatternsProvider(nil)
	for path, want := range map[string]string{
		"/2025/03":          "/blog",
		"/2025/03/":         "/blog",
		"/2025/3":           "/blog",
		"/2025/03/14":       "/blog",
		"/2025/03/14/":      "/blog",
		"/2025/03/page/2":   "/blog",
		"/2025/03/feed":     "/blog",
		"/2025/03/my-post":  "/blog/my-post",
		"/2025/03/14/a-day": "/blog/a-day",
	} {
		if m, _ := p.Resolve(context.Background(), path); m == nil || m.Target != want || m.Status != 301 {
			t.Errorf("%s: got %+v, want %s", path, m, want)
		}
	}
	// Not a month or a day: left to the site.
	for _, path := range []string{"/2025/13", "/2025/00", "/2025/03/32", "/2025/03/00"} {
		if m, _ := p.Resolve(context.Background(), path); m != nil && m.Rule == "wp-date-archive" {
			t.Errorf("%s: not a date, got %+v", path, m)
		}
	}
}

// A lone year is a year archive only when no page has that name: the
// provider runs before pages are looked up.
func TestWPPatternsYearArchiveYieldsToPages(t *testing.T) {
	taken := map[string]bool{"/2020": true}
	p := NewWPPatternsProvider(nil).WithTargets(func(context.Context) PostTargets {
		return PostTargets{Archive: "/journal", Post: func(s string) string { return "/journal/" + s },
			Taken: func(_ context.Context, path string) bool { return taken[path] }}
	})
	if m, _ := p.Resolve(context.Background(), "/2025"); m == nil || m.Target != "/journal" {
		t.Errorf("/2025: got %+v, want /journal", m)
	}
	if m, _ := p.Resolve(context.Background(), "/2025/page/2"); m == nil || m.Target != "/journal" {
		t.Errorf("/2025/page/2: got %+v, want /journal", m)
	}
	if m, _ := p.Resolve(context.Background(), "/2020"); m != nil {
		t.Errorf("/2020 is a page: got %+v", m)
	}
}

// The page numbers and feeds WordPress adds to an archive or a post land on
// the archive or the post: Hatamoto numbers pages with ?page=.
func TestWPPatternsPagedAndFeedArchives(t *testing.T) {
	p := NewWPPatternsProvider(nil)
	for path, want := range map[string]string{
		"/category/rides/page/2":         "/category/rides",
		"/category/rides/page/2/":        "/category/rides",
		"/category/rides/gravel/page/3":  "/category/rides/gravel",
		"/journal/page/2":                "/journal",
		"/product-category/bikes/page/2": "/product-category/bikes",
		"/category/rides/feed":           "/category/rides",
		"/category/rides/feed/atom":      "/category/rides",
		"/replace-a-chain/feed":          "/replace-a-chain",
		"/author/jane/feed/":             "/author/jane",
	} {
		if m, _ := p.Resolve(context.Background(), path); m == nil || m.Target != want || m.Status != 301 {
			t.Errorf("%s: got %+v, want %s", path, m, want)
		}
	}
	for _, path := range []string{"/category/rides/page", "/category/rides/page/two", "/feed-us", "/about/feeding"} {
		if m, _ := p.Resolve(context.Background(), path); m != nil {
			t.Errorf("%s: got %+v, want no match", path, m)
		}
	}
}

// With the trailing slash on, targets carry it, so the visitor makes one hop.
func TestWPPatternsPublicTargets(t *testing.T) {
	p := NewWPPatternsProvider(nil).WithTargets(func(context.Context) PostTargets {
		return PostTargets{Archive: "/journal", Post: func(s string) string { return "/" + s },
			Public: func(s string) string { return s + "/" }}
	})
	for path, want := range map[string]string{
		"/feed/":                  "/feed.xml",
		"/comments/feed/":         "/journal/",
		"/2025/03/":               "/journal/",
		"/2025/03/a-post/":        "/a-post/",
		"/category/rides/page/2/": "/category/rides/",
	} {
		if m, _ := p.Resolve(context.Background(), path); m == nil || m.Target != want {
			t.Errorf("%s: got %+v, want %s", path, m, want)
		}
	}
}

// A site that kept its dated permalinks has its posts at these very addresses.
func TestWPPatternsLeaveDatedPostsAlone(t *testing.T) {
	p := NewWPPatternsProvider(nil).WithTargets(func(context.Context) PostTargets {
		return PostTargets{Archive: "/blog", Post: func(string) string { return "" }}
	})
	for _, path := range []string{"/2020/05/hello-world", "/2020/05/17/hello-world"} {
		if m, _ := p.Resolve(context.Background(), path); m != nil {
			t.Errorf("%s: the post's own address, got %+v", path, m)
		}
	}
}
