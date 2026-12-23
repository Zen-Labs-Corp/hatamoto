package render

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
)

func assetTheme(t *testing.T, base string) *Theme {
	t.Helper()
	fsys := fstest.MapFS{
		"assets/css/base.css":           mapFile(base),
		"assets/css/sections/zeta.css":  mapFile(".zeta{}"),
		"assets/css/sections/alpha.css": mapFile(".alpha{}"),
		"assets/js/hm.js":               mapFile("console.log(1)"),
		"assets/img/logo.svg":           mapFile("<svg/>"),
	}
	th, err := LoadTheme(Chain{fsys})
	if err != nil {
		t.Fatal(err)
	}
	return th
}

func TestAssetsBuildBundleOrderAndHash(t *testing.T) {
	t.Parallel()
	css, js, name := buildBundle(assetTheme(t, ".base{}"))
	got := string(css)
	if !(strings.Index(got, ".base") < strings.Index(got, ".alpha") && strings.Index(got, ".alpha") < strings.Index(got, ".zeta")) {
		t.Fatalf("order wrong: %q", got)
	}
	if string(js) != "console.log(1)" {
		t.Fatalf("js: %q", js)
	}
	if !regexp.MustCompile(`^theme\.[0-9a-f]{12}\.css$`).MatchString(name) {
		t.Fatalf("name %q", name)
	}
	_, _, again := buildBundle(assetTheme(t, ".base{}"))
	_, _, changed := buildBundle(assetTheme(t, ".base2{}"))
	if name != again || name == changed {
		t.Fatalf("hash stability: %s %s %s", name, again, changed)
	}
}

func TestAssetsHandler(t *testing.T) {
	t.Parallel()
	th := assetTheme(t, ".base{}")
	h := th.AssetHandler()
	_, _, name := buildBundle(th)

	get := func(p string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, AssetPrefix+p, nil))
		return rec
	}

	rec := get(name)
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("bundle: %d %v", rec.Code, rec.Header())
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("missing ACAO: %v", rec.Header())
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") || rec.Header().Get("ETag") == "" {
		t.Fatalf("headers: %v", rec.Header())
	}
	if !strings.Contains(rec.Body.String(), ".zeta{}") {
		t.Fatalf("body: %s", rec.Body.String())
	}

	// Conditional request hits 304.
	req := httptest.NewRequest(http.MethodGet, AssetPrefix+name, nil)
	req.Header.Set("If-None-Match", rec.Header().Get("ETag"))
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusNotModified {
		t.Fatalf("etag: %d", rec2.Code)
	}

	for _, p := range []string{"hm.js", "img/logo.svg"} {
		r := get(p)
		if r.Code != 200 || r.Header().Get("Cache-Control") != "public, max-age=300" {
			t.Errorf("%s: %d %v", p, r.Code, r.Header())
		}
	}
	for _, p := range []string{"nope.css", "img", "img/", "../theme.json", "", "css/../../x"} {
		if r := get(p); r.Code != http.StatusNotFound {
			t.Errorf("%q: want 404 got %d", p, r.Code)
		}
	}
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, httptest.NewRequest(http.MethodPost, AssetPrefix+name, nil))
	if rec3.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d", rec3.Code)
	}
}

func TestAssetHandlerServesEmbeddedFonts(t *testing.T) {
	e, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Geist-Variable.woff2"} {
		w := httptest.NewRecorder()
		e.AssetHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, AssetPrefix+"fonts/"+name, nil))
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "font/woff2" || w.Body.Len() < 10000 {
			t.Errorf("%s: %d %q len=%d", name, w.Code, w.Header().Get("Content-Type"), w.Body.Len())
		}
	}
	// The mono face was dropped for the system stack; it must not creep back.
	w := httptest.NewRecorder()
	e.AssetHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, AssetPrefix+"fonts/GeistMono-Variable.woff2", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("dropped mono font: %d, want 404", w.Code)
	}
}

func versionTheme(t *testing.T) *Theme {
	t.Helper()
	fsys := fstest.MapFS{
		"assets/css/base.css": mapFile(`@font-face{src:url("/theme/assets/fonts/a.woff2") format("woff2")}` +
			`@font-face{src:url(fonts/b.woff) format("woff")}` +
			`.x{background:url('img/bg.png#f')}` +
			`.y{background:url(data:image/png;base64,AAAA)}` +
			`.z{background:url(https://example.org/a.png)}` +
			`.q{background:url(/theme/assets/fonts/a.woff2?v=pinned)}` +
			`.m{background:url(/theme/assets/missing.png)}` +
			`.o{background:url(../outside.png)}` +
			`.e{background:url(/media/x.jpg)}`),
		"assets/js/hm.js":       mapFile("console.log(1)"),
		"assets/fonts/a.woff2":  mapFile("AAA"),
		"assets/fonts/b.woff":   mapFile("BBB"),
		"assets/img/bg.png":     mapFile("PNG"),
		"assets/img/other.png":  mapFile("PNG2"),
		"assets/img/logo.svg":   mapFile("<svg/>"),
		"assets/icons/icon.png": mapFile("ICON"),
	}
	th, err := LoadTheme(Chain{fsys})
	if err != nil {
		t.Fatal(err)
	}
	return th
}

func TestBundleVersionsAssetURLs(t *testing.T) {
	t.Parallel()
	th := versionTheme(t)
	css, _, name := buildBundle(th)
	got := string(css)
	v := func(s string) string { return assetVersion([]byte(s)) }
	for _, want := range []string{
		`url("/theme/assets/fonts/a.woff2?v=` + v("AAA") + `")`,
		`url(/theme/assets/fonts/b.woff?v=` + v("BBB") + `)`,
		`url('/theme/assets/img/bg.png?v=` + v("PNG") + `#f')`,
		`url(data:image/png;base64,AAAA)`,
		`url(https://example.org/a.png)`,
		`url(/theme/assets/fonts/a.woff2?v=pinned)`,
		`url(/theme/assets/missing.png)`,
		`url(../outside.png)`,
		`url(/media/x.jpg)`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("bundle lacks %s\n%s", want, got)
		}
	}
	// A changed font changes the bundle name, so the stylesheet is refetched.
	fsys := fstest.MapFS{}
	for k, f := range th.chain[0].(fstest.MapFS) {
		fsys[k] = f
	}
	fsys["assets/fonts/a.woff2"] = mapFile("AAA2")
	th2, err := LoadTheme(Chain{fsys})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, name2 := buildBundle(th2); name2 == name {
		t.Fatalf("bundle name did not change with the font: %s", name)
	}
}

func TestAssetHandlerImmutableOnlyForCurrentVersion(t *testing.T) {
	t.Parallel()
	th := versionTheme(t)
	h := th.AssetHandler()
	_, js, _ := buildBundle(th)
	cc := func(p string) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, AssetPrefix+p, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", p, rec.Code)
		}
		return rec.Header().Get("Cache-Control")
	}
	const immutable, short = "public, max-age=31536000, immutable", "public, max-age=300"
	cur := assetVersion([]byte("AAA"))
	cases := []struct{ path, want string }{
		{"fonts/a.woff2", short},
		{"fonts/a.woff2?v=" + cur, immutable},
		{"fonts/a.woff2?v=" + assetVersion([]byte("old")), short},
		{"fonts/a.woff2?v=", short},
		{"fonts/b.woff?v=" + cur, short}, // another file's version
		{"hm.js", short},
		{"hm.js?v=" + assetVersion(js), immutable},
		{"hm.js?v=stale", short},
		{"img/logo.svg?v=" + assetVersion([]byte("<svg/>")), immutable},
		{"icons/icon.png", "public, max-age=2592000"},
		{"icons/icon.png?v=" + assetVersion([]byte("ICON")), immutable},
	}
	for _, c := range cases {
		if got := cc(c.path); got != c.want {
			t.Errorf("%s: Cache-Control %q, want %q", c.path, got, c.want)
		}
	}
}

func TestAssetTemplateFunc(t *testing.T) {
	t.Parallel()
	th := versionTheme(t)
	want := "/theme/assets/img/other.png?v=" + assetVersion([]byte("PNG2"))
	if got := versionedAssetURL(th.chain, "img/other.png"); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	for _, n := range []string{"img/none.png", "../x", ""} {
		if got := versionedAssetURL(th.chain, n); strings.Contains(got, "?") {
			t.Errorf("%q should stay plain, got %q", n, got)
		}
	}
}

// A theme's own layout can version its links with the asset function, and the
// default theme's embedded font reaches the page through the bundle with a
// version that is served immutable.
func TestAssetFuncInLayoutAndBundleFont(t *testing.T) {
	t.Parallel()
	layer := fstest.MapFS{
		"layouts/base.html": mapFile(`<!doctype html><html><head><link rel="stylesheet" href="{{.CSSHref}}"></head><body><script src="{{asset "js/site.js"}}"></script><img src="{{asset "img/none.png"}}">{{template "plugin-body" .}}</body></html>`),
		"assets/js/site.js": mapFile("var a=1"),
	}
	e := newTestEngine(t, Options{Layers: []fs.FS{layer}})
	out := renderToString(t, e, minimalView())
	want := `<script src="/theme/assets/js/site.js?v=` + assetVersion([]byte("var a=1")) + `">`
	if !strings.Contains(out, want) || !strings.Contains(out, `<img src="/theme/assets/img/none.png">`) {
		t.Fatalf("layout output:\n%s", out)
	}

	h := e.AssetHandler()
	css := regexp.MustCompile(`/theme/assets/theme\.[0-9a-f]{12}\.css`).FindString(out)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, css, nil))
	font := regexp.MustCompile(`url\("(/theme/assets/fonts/Geist-Variable\.woff2\?v=[0-9a-f]{12})"\)`).FindStringSubmatch(rec.Body.String())
	if font == nil {
		t.Fatalf("bundle does not version the Geist font url:\n%.400s", rec.Body.String())
	}
	fr := httptest.NewRecorder()
	h.ServeHTTP(fr, httptest.NewRequest(http.MethodGet, font[1], nil))
	if fr.Code != 200 || fr.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("font: %d %v", fr.Code, fr.Header())
	}
}

// countFS counts the files opened through it.
type countFS struct {
	fs.FS
	opens atomic.Int64
}

func (c *countFS) Open(name string) (fs.File, error) {
	c.opens.Add(1)
	return c.FS.Open(name)
}

// The asset function reads and hashes a file once per compiled chain, however
// many times a page render calls it, and remembers a missing file too.
func TestAssetFuncMemoizes(t *testing.T) {
	t.Parallel()
	cfs := &countFS{FS: fstest.MapFS{"assets/fonts/a.woff2": mapFile("AAA")}}
	asset := newAssetFunc(Chain{cfs})
	first := asset("fonts/a.woff2")
	if want := "/theme/assets/fonts/a.woff2?v=" + assetVersion([]byte("AAA")); first != want {
		t.Fatalf("got %q want %q", first, want)
	}
	opened := cfs.opens.Load()
	if opened == 0 {
		t.Fatal("the first call did not read the file")
	}
	for range 5 {
		if got := asset("fonts/a.woff2"); got != first {
			t.Fatalf("second call %q differs from %q", got, first)
		}
		if got := asset("/fonts/a.woff2"); got != first {
			t.Fatalf("leading slash %q differs from %q", got, first)
		}
	}
	if n := cfs.opens.Load(); n != opened {
		t.Fatalf("chain read %d more times after the first call", n-opened)
	}
	miss := asset("fonts/none.woff2")
	opened = cfs.opens.Load()
	if asset("fonts/none.woff2") != miss || cfs.opens.Load() != opened {
		t.Fatal("a missing file is looked up again")
	}
}

func TestBundleCSSIsMinified(t *testing.T) {
	t.Parallel()
	th := assetTheme(t, "/* header */\n.base {\n  color: red ;\n  margin: 0  auto;\n}\n@font-face { src: url(\"/theme/assets/f.woff2\") format(\"woff2\"); }\n")
	css, _, name := buildBundle(th)
	want := `.base{color:red;margin:0 auto}@font-face{src:url("/theme/assets/f.woff2") format("woff2")}.alpha{}.zeta{}`
	if string(css) != want {
		t.Fatalf("got  %q\nwant %q", css, want)
	}
	// The name is the hash of the served bytes: another formatting of the same
	// rules is the same file.
	_, _, same := buildBundle(assetTheme(t, ".base{color:red;margin:0 auto}@font-face{src:url(\"/theme/assets/f.woff2\") format(\"woff2\")}"))
	if name != same {
		t.Errorf("name depends on source whitespace: %s vs %s", name, same)
	}
}

// Every stylesheet of the embedded default theme keeps its rules through the
// minifier: the blocks, @-rules, quoted strings and url() targets are the same
// as in the source, and the file gets smaller.
func TestDefaultThemeCSSMinifyKeepsRules(t *testing.T) {
	t.Parallel()
	th, err := LoadTheme(Chain{DefaultFS()})
	if err != nil {
		t.Fatal(err)
	}
	names, _ := th.chain.Glob("assets/css/*.css") // includes base.css
	sect, _ := th.chain.Glob("assets/css/sections/*.css")
	names = append(names, sect...)
	comment := regexp.MustCompile(`(?s)/\*.*?\*/`)
	quoted := regexp.MustCompile(`"[^"]*"|'[^']*'`)
	for _, n := range names {
		b, err := th.chain.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		src := comment.ReplaceAllString(string(b), "")
		got := minifyCSS(string(b))
		for _, tok := range []string{"{", "}", "@media", "@font-face", "@keyframes", "@supports", "url("} {
			if strings.Count(src, tok) != strings.Count(got, tok) {
				t.Errorf("%s: %q appears %d times in the source and %d after minifying", n, tok, strings.Count(src, tok), strings.Count(got, tok))
			}
		}
		if a, g := quoted.FindAllString(src, -1), quoted.FindAllString(got, -1); strings.Join(a, "\x00") != strings.Join(g, "\x00") {
			t.Errorf("%s: quoted strings differ: %d in the source, %d after minifying", n, len(a), len(g))
		}
		if strings.Contains(got, "/*") {
			t.Errorf("%s: a comment survived", n)
		}
		if len(got) >= len(b) {
			t.Errorf("%s: %d bytes became %d", n, len(b), len(got))
		}
	}
}

// A theme with "defaultCSS": false gets only its own stylesheets in the bundle;
// without it the default theme's (wp-compat.css, sections/*.css) follow its own.
func TestBundleDefaultCSSOptOut(t *testing.T) {
	t.Parallel()
	own := func(manifest string) *Theme {
		th, err := LoadTheme(layered([]fs.FS{fstest.MapFS{
			"theme.json":                   {Data: []byte(manifest)},
			"assets/css/base.css":          {Data: []byte(".own-base{color:red}")},
			"assets/css/sections/hero.css": {Data: []byte(".own-hero{margin:0}")},
		}}))
		if err != nil {
			t.Fatal(err)
		}
		return th
	}
	css, _, _ := buildBundle(own(`{"name":"own","defaultCSS":false}`))
	if string(css) != ".own-base{color:red}.own-hero{margin:0}" {
		t.Errorf("opted out: bundle %q, want the theme's own CSS only", css)
	}
	css, _, _ = buildBundle(own(`{"name":"own"}`))
	if !strings.HasPrefix(string(css), ".own-base{color:red}") || !strings.Contains(string(css), ".wp-block-image") {
		t.Errorf("default: the default theme's CSS must follow the theme's own (%d bytes)", len(css))
	}
}
