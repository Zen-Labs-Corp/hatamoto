package wpimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// designSiteServer serves the classic Astra-like fixture as the old site.
func designSiteServer(t *testing.T, hits *[]string) *httptest.Server {
	t.Helper()
	home := string(readDesignFixture(t, "classic-astra/home.html"))
	css := readDesignFixture(t, "classic-astra/style.css")
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*hits = append(*hits, r.URL.Path)
		mu.Unlock()
		switch {
		case r.URL.Path == "/":
			// The fixture names its own host; point it at the test server.
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(strings.ReplaceAll(home, "http://old.example.test", "http://"+r.Host)))
		case strings.HasSuffix(r.URL.Path, "/themes/astra/style.css"):
			w.Header().Set("Content-Type", "text/css")
			w.Write(css)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestImportDesignReadsTheLiveSite(t *testing.T) {
	var hits []string
	srv := designSiteServer(t, &hits)
	r := seoTestRunner(t, srv.URL, Options{SkipMedia: true})
	r.dump.Items = []Item{{Type: "post", Status: wpPublish}, {Type: "post", Status: wpPublish}, {Type: "page", Status: wpPublish}}
	if err := r.importDesign(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := r.res.Design
	if d == nil {
		t.Fatal("no design on the result")
	}
	p := d.Profile
	if p.Colors.Primary != "#1e6fd9" || p.Colors.Accent != "#f59e0b" || p.Header != "logo-left" || p.FooterColumns != 3 {
		t.Errorf("profile %+v", p)
	}
	if p.BodyFont.Family != "Inter" || p.HeadingFont.Family != "Merriweather" || p.SiteType != "blog" || p.Theme != "Astra" {
		t.Errorf("profile %+v", p)
	}
	if !strings.Contains(d.Source, "static") || strings.Contains(d.Source, "global-styles") {
		t.Errorf("source %q", d.Source)
	}
	if d.Logo != "not found" || len(r.res.Warnings) != 0 {
		t.Errorf("logo %q warnings %v", d.Logo, r.res.Warnings)
	}
	for _, h := range hits {
		if h != "/" && !strings.HasSuffix(h, "/themes/astra/style.css") {
			t.Errorf("unexpected request %q (the other-origin stylesheet must not be fetched)", h)
		}
	}
}

func TestImportDesignGlobalStylesWinOverStatic(t *testing.T) {
	var hits []string
	srv := designSiteServer(t, &hits)
	r := seoTestRunner(t, srv.URL, Options{SkipMedia: true})
	r.dump.Design = &DesignInput{ThemeSlug: "example-block", ThemeName: "Example Block", BlockTheme: true,
		GlobalStyles: readDesignFixture(t, "block-theme/global-styles.json"), UserStyles: readDesignFixture(t, "block-theme/user-styles.json")}
	if err := r.importDesign(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := r.res.Design
	if d == nil || !strings.HasPrefix(d.Source, "global-styles") {
		t.Fatalf("design %+v", d)
	}
	if d.Profile.Colors.Background != "#ffffff" || d.Profile.Theme != "Example Block" || d.Profile.HeadingFont.Family != "Merriweather" {
		t.Errorf("profile %+v", d.Profile)
	}
}

func TestImportDesignUnreachableHostIsNotAWarning(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	r := seoTestRunner(t, url, Options{SkipMedia: true})
	if err := r.importDesign(context.Background()); err != nil {
		t.Fatalf("importDesign: %v", err)
	}
	if len(r.res.Warnings) != 0 {
		t.Errorf("warnings %v", r.res.Warnings)
	}
	if r.res.Design != nil {
		t.Errorf("nothing was read, want no design: %+v", r.res.Design)
	}
}

func TestImportDesignKeepsTheStoredThemeWhenTheSiteIsGone(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	r := seoTestRunner(t, url, Options{SkipMedia: true})
	// Over REST the theme is known even though the homepage is not reachable.
	r.dump.Design = &DesignInput{ThemeSlug: "astra", ThemeName: "Astra", LogoURL: "http://x/logo.png"}
	if err := r.importDesign(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := r.res.Design
	if d == nil || d.Source != "static+preset" && d.Source != "preset" {
		t.Fatalf("design %+v", d)
	}
	if d.Logo != "not found" || len(r.res.Warnings) != 0 {
		t.Errorf("logo %q (media off) warnings %v", d.Logo, r.res.Warnings)
	}
	found := false
	for _, n := range d.Notes {
		found = found || strings.Contains(n, "defaults of Astra")
	}
	if !found {
		t.Errorf("notes %v", d.Notes)
	}
}

func TestImportDesignNoLiveMakesNoRequest(t *testing.T) {
	var hits []string
	srv := designSiteServer(t, &hits)
	r := seoTestRunner(t, srv.URL, Options{SkipMedia: true, NoDesignLive: true})
	if err := r.importDesign(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 || r.res.Design != nil {
		t.Errorf("hits %v design %+v", hits, r.res.Design)
	}
}

func TestImportDesignRefusesAnotherOrigin(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The client follows the redirect (safefetch guards the address); what comes back is dropped.
		w.Write([]byte(`<link rel="stylesheet" href="/wp-content/themes/astra/style.css"><body style="x">`))
	}))
	defer other.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/", http.StatusFound)
	}))
	defer site.Close()
	r := seoTestRunner(t, site.URL, Options{SkipMedia: true})
	_ = r.importDesign(context.Background())
	if r.res.Design != nil || len(r.res.Warnings) != 0 {
		t.Errorf("design %+v warnings %v", r.res.Design, r.res.Warnings)
	}
}

// A classic theme still gets the core default global styles from WordPress; those
// must not override what the pages and stylesheets say.
func TestImportDesignIgnoresCoreDefaultGlobalStylesOfAClassicTheme(t *testing.T) {
	var hits []string
	srv := designSiteServer(t, &hits)
	r := seoTestRunner(t, srv.URL, Options{SkipMedia: true})
	r.dump.Design = &DesignInput{ThemeSlug: "astra", ThemeName: "Astra", BlockTheme: false,
		GlobalStyles: readDesignFixture(t, "classic-core-defaults/global-styles.json")}
	if err := r.importDesign(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := r.res.Design
	if d == nil {
		t.Fatal("no design")
	}
	if d.Profile.Colors.Primary != "#1e6fd9" || d.Profile.Colors.Background == "#ffffff" && d.Profile.Colors.Text == "#000000" {
		t.Errorf("core defaults overrode the site: %+v", d.Profile.Colors)
	}
	if strings.Contains(d.Source, "global-styles") {
		t.Errorf("source %q", d.Source)
	}
}

// WordPress before 6.3 leaves is_block_theme out and a classic theme with a theme.json
// still reports block-templates support: the core grey button must not beat the site's.
func TestImportDesignWithoutBlockFieldKeepsTheStaticButton(t *testing.T) {
	var hits []string
	srv := designSiteServer(t, &hits)
	d := loadDesignSite(t, &designSite{noBlockField: true, supports: `"block-templates":true`}, true)
	if d.Design == nil {
		t.Fatal("no design read")
	}
	r := seoTestRunner(t, srv.URL, Options{SkipMedia: true})
	in := *d.Design
	in.ThemeSlug, in.ThemeName = "astra", "Astra"
	in.GlobalStyles = readDesignFixture(t, "classic-core-defaults/global-styles.json")
	r.dump.Design = &in
	if err := r.importDesign(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := r.res.Design.Profile.Colors.Primary; got != "#1e6fd9" {
		t.Errorf("primary %q, want the static #1e6fd9", got)
	}
}
