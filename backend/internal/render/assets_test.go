package render

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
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
