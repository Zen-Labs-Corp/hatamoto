package gallery

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testPrefix = "/t/fixture-ok"

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func readFile(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRebase_RewritesRootRelativeAndAbsolute(t *testing.T) {
	base, _ := url.Parse("https://demo.example.test")
	dir := writeTree(t, map[string]string{
		"index.html": `<link rel="stylesheet" href="/theme/assets/a.css">` +
			`<a href="/">home</a><a href="/about/">about</a><a href="/about/#top">x</a>` +
			`<img src="/media/a.png" srcset="/media/a.png 1x, /media/b.png 2x">` +
			`<form action="/search"></form><video poster="/media/p.png"></video>` +
			`<meta property="og:image" content="https://demo.example.test/media/a.png">` +
			`<meta name="viewport" content="width=device-width">` +
			`<a href="//cdn.example.test/x.js">cdn</a><a href="https://demo.example.test.other/x">o</a>` +
			`<a href="/t/fixture-ok/already/">done</a><a href="https://elsewhere.test/x">ext</a>` +
			`<div style="background:url(&#34;/media/bg.png&#34;)"></div><style>.a{background:url('/media/s.png')}</style>`,
		"theme/assets/a.css": `@import "/theme/assets/b.css"; .a{background:url(/media/a.png)} .b{background:url(//cdn.example.test/z.png)}`,
		"sitemap.xml":        `<loc>https://demo.example.test/about/</loc><loc>https://demo.example.test</loc>`,
		"media/a.png":        "/media/a.png",
	})
	changed, err := Rebase(dir, testPrefix, base)
	if err != nil {
		t.Fatal(err)
	}
	if changed != 3 {
		t.Errorf("changed = %d, want 3 (html, css, xml)", changed)
	}
	idx := readFile(t, dir, "index.html")
	for _, want := range []string{
		`href="/t/fixture-ok/theme/assets/a.css"`, `href="/t/fixture-ok/"`, `href="/t/fixture-ok/about/"`,
		`href="/t/fixture-ok/about/#top"`, `src="/t/fixture-ok/media/a.png"`,
		`srcset="/t/fixture-ok/media/a.png 1x, /t/fixture-ok/media/b.png 2x"`, `action="/t/fixture-ok/search"`,
		`poster="/t/fixture-ok/media/p.png"`, `content="/t/fixture-ok/media/a.png"`, `content="width=device-width"`,
		`href="//cdn.example.test/x.js"`, `href="https://demo.example.test.other/x"`,
		`href="/t/fixture-ok/already/"`, `href="https://elsewhere.test/x"`,
		`url(&#34;/t/fixture-ok/media/bg.png&#34;)`, `url('/t/fixture-ok/media/s.png')`,
	} {
		if !strings.Contains(idx, want) {
			t.Errorf("index.html lacks %s\n%s", want, idx)
		}
	}
	if strings.Contains(idx, "/t/fixture-ok/t/fixture-ok") {
		t.Errorf("an already-prefixed URL was prefixed twice:\n%s", idx)
	}
	css := readFile(t, dir, "theme/assets/a.css")
	for _, want := range []string{`@import "/t/fixture-ok/theme/assets/b.css"`, `url(/t/fixture-ok/media/a.png)`, `url(//cdn.example.test/z.png)`} {
		if !strings.Contains(css, want) {
			t.Errorf("a.css lacks %s\n%s", want, css)
		}
	}
	if got := readFile(t, dir, "sitemap.xml"); got != `<loc>/t/fixture-ok/about/</loc><loc>/t/fixture-ok/</loc>` {
		t.Errorf("sitemap.xml = %s", got)
	}
	if got := readFile(t, dir, "media/a.png"); got != "/media/a.png" {
		t.Errorf("binary file was rewritten: %s", got)
	}
}

func TestRebase_Idempotent(t *testing.T) {
	base, _ := url.Parse("https://demo.example.test")
	dir := writeTree(t, map[string]string{"index.html": `<a href="/x">x</a><a href="https://demo.example.test/y">y</a>`})
	if _, err := Rebase(dir, testPrefix, base); err != nil {
		t.Fatal(err)
	}
	first := readFile(t, dir, "index.html")
	changed, err := Rebase(dir, testPrefix, base)
	if err != nil || changed != 0 {
		t.Fatalf("second run: changed=%d err=%v", changed, err)
	}
	if readFile(t, dir, "index.html") != first {
		t.Error("second run changed the output")
	}
}

func TestCheckLinks_FlagsMissingStylesheet(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"index.html": `<link rel="stylesheet" href="/t/fixture-ok/theme/assets/ok.css">` +
			`<link rel="stylesheet" href="/t/fixture-ok/theme/assets/missing.css">` +
			`<link rel="stylesheet" href="/theme/assets/unrebased.css">` +
			`<link rel="icon" href="/t/fixture-ok/gone.ico">` +
			`<link rel="stylesheet" href="https://cdn.example.test/x.css">` +
			`<script src="/t/fixture-ok/js/gone.js"></script><img src="/t/fixture-ok/media/a.png"><a href="/t/fixture-ok/about/">a</a>`,
		"theme/assets/ok.css": `.a{background:url(/t/fixture-ok/media/a.png)} .b{background:url(/t/fixture-ok/media/gone.png)}`,
		"media/a.png":         "png",
		"about/index.html":    "<p>about</p>",
	})
	errs, warns, err := CheckLinks(dir, testPrefix)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 2 || !strings.Contains(errs[0], "missing.css") || !strings.Contains(errs[1], "unrebased.css") {
		t.Errorf("errs = %q", errs)
	}
	if joined := strings.Join(warns, "\n"); len(warns) != 2 || !strings.Contains(joined, "gone.js") || !strings.Contains(joined, "gone.png") {
		t.Errorf("warns = %q", warns)
	}
}

func TestCheckLinks_IgnoresVersionQueryOnPluginAssets(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"index.html": `<link rel="stylesheet" href="/t/fixture-ok/p/listings/assets/map.css?v=0.6.0">` +
			`<link rel="stylesheet" href="/t/fixture-ok/p/listings/assets/gone.css?v=0.6.0">`,
		"p/listings/assets/map.css": ".a{}",
	})
	errs, _, err := CheckLinks(dir, testPrefix)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 1 || !strings.Contains(errs[0], "gone.css") {
		t.Errorf("errs = %q, want only gone.css", errs)
	}
}

func TestCheckLinks_CleanBuild(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"index.html":          `<link rel="stylesheet" href="/t/fixture-ok/theme/assets/ok.css"><a href="/t/fixture-ok/">h</a>`,
		"theme/assets/ok.css": `.a{color:red}`,
	})
	errs, warns, err := CheckLinks(dir, testPrefix)
	if err != nil || len(errs) != 0 || len(warns) != 0 {
		t.Errorf("errs=%q warns=%q err=%v", errs, warns, err)
	}
}

func TestManifestOf_SkipsBuildFiles(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"index.html": "<p>x</p>", "theme/assets/a.css": "a{}", "result.json": "{}", "manifest.json": "{}",
	})
	m, err := ManifestOf(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Files) != 2 || m.Files["index.html"].Size != 8 || m.Files["index.html"].SHA256 == "" ||
		!strings.HasPrefix(m.Files["theme/assets/a.css"].Type, "text/css") {
		t.Errorf("manifest = %+v", m.Files)
	}
}
