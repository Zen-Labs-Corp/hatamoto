package render

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func preloadLayer(manifest string) fstest.MapFS {
	return fstest.MapFS{
		"theme.json":              mapFile(manifest),
		"assets/fonts/body.woff2": mapFile("BODY"),
		"assets/fonts/head.woff":  mapFile("HEAD"),
		"assets/img/hero.webp":    mapFile("HERO"),
		"assets/js/app.js":        mapFile("var a"),
		"assets/css/base.css":     mapFile(`@font-face{font-family:B;src:url("/theme/assets/fonts/body.woff2") format("woff2")}`),
	}
}

func TestThemePreloadHead(t *testing.T) {
	t.Parallel()
	c := Chain{preloadLayer(`{"name":"t"}`)}
	v := func(s string) string { return assetVersion([]byte(s)) }
	got := string(themePreloadHead(c, []string{
		"fonts/body.woff2",
		"/theme/assets/fonts/head.woff", // the full public address is accepted
		"img/hero.webp",
		"fonts/body.woff2", // duplicate
		"js/app.js",        // not a font or image
		"fonts/missing.woff2",
		"../theme.json",
		"fonts/body.woff2?x=1",
	}))
	want := `<link rel="preload" href="/theme/assets/fonts/body.woff2?v=` + v("BODY") + `" as="font" type="font/woff2" crossorigin>` +
		`<link rel="preload" href="/theme/assets/fonts/head.woff?v=` + v("HEAD") + `" as="font" type="font/woff" crossorigin>` +
		`<link rel="preload" href="/theme/assets/img/hero.webp?v=` + v("HERO") + `" as="image">`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if themePreloadHead(c, nil) != "" {
		t.Error("no list, no markup")
	}
	many := []string{"fonts/body.woff2", "fonts/head.woff", "img/hero.webp", "fonts/body.woff2", "img/hero.webp"}
	if n := strings.Count(string(themePreloadHead(c, many)), "<link"); n != 3 {
		t.Errorf("distinct entries: %d links", n)
	}
}

func TestThemePreloadCapped(t *testing.T) {
	t.Parallel()
	layer := fstest.MapFS{}
	var names []string
	for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
		layer["assets/fonts/"+n+".woff2"] = mapFile(n)
		names = append(names, "fonts/"+n+".woff2")
	}
	if got := strings.Count(string(themePreloadHead(Chain{layer}, names)), "<link"); got != MaxThemePreload {
		t.Fatalf("%d links, want %d", got, MaxThemePreload)
	}
}

// The preloaded address is the one the bundle's @font-face uses, so the
// browser reuses the preloaded response instead of fetching the font twice.
func TestThemePreloadMatchesStylesheetURL(t *testing.T) {
	t.Parallel()
	layer := preloadLayer(`{"name":"t","preload":["fonts/body.woff2","img/hero.webp"]}`)
	layer["layouts/base.html"] = mapFile(`<!doctype html><html><head><link rel="stylesheet" href="{{.CSSHref}}">{{template "plugin-head" .}}</head><body>{{template "plugin-body" .}}</body></html>`)
	e := newTestEngine(t, Options{Layers: []fs.FS{layer}})
	out := renderToString(t, e, minimalView())

	re := regexp.MustCompile(`<link rel="preload" href="(/theme/assets/fonts/body\.woff2\?v=[0-9a-f]{12})" as="font" type="font/woff2" crossorigin>`)
	m := re.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no font preload in head:\n%s", out)
	}
	if !strings.Contains(out, `<link rel="preload" href="/theme/assets/img/hero.webp?v=`) {
		t.Errorf("no image preload:\n%s", out)
	}
	if strings.Index(out, m[0]) > strings.Index(out, "</head>") {
		t.Error("preload is outside <head>")
	}
	if strings.Count(out, "rel=\"preload\"") != 2 {
		t.Errorf("want 2 preloads:\n%s", out)
	}
	css := bundleCSS(t, e, out)
	if !strings.Contains(css, `url("`+m[1]+`")`) {
		t.Fatalf("bundle does not use the preloaded address %s:\n%.300s", m[1], css)
	}
}

func TestThemeWithoutPreloadAddsNothing(t *testing.T) {
	t.Parallel()
	e := newTestEngine(t, Options{})
	if out := renderToString(t, e, minimalView()); strings.Contains(out, `rel="preload"`) {
		t.Fatalf("default theme preloads nothing:\n%s", out)
	}
}

func bundleCSS(t *testing.T, e *Engine, page string) string {
	t.Helper()
	href := regexp.MustCompile(`/theme/assets/theme\.[0-9a-f]{12}\.css`).FindString(page)
	rec := httptest.NewRecorder()
	e.AssetHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, href, nil))
	return rec.Body.String()
}
