package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
)

func testPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 640, 400))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// testWebP is a minimal extended-format WebP header, enough for DecodeConfig.
func testWebP(w, h int) []byte {
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(22))
	b.WriteString("WEBPVP8X")
	binary.Write(&b, binary.LittleEndian, uint32(10))
	b.Write([]byte{0, 0, 0, 0})
	b.Write([]byte{byte(w - 1), byte((w - 1) >> 8), byte((w - 1) >> 16)})
	b.Write([]byte{byte(h - 1), byte((h - 1) >> 8), byte((h - 1) >> 16)})
	return b.Bytes()
}

func themeFiles(t *testing.T, name, shot string, img []byte) map[string]string {
	t.Helper()
	manifest := `{"name":"` + name + `","version":"1.0.0"}`
	if shot != "" {
		manifest = `{"name":"` + name + `","version":"1.0.0","screenshot":"` + shot + `"}`
	}
	f := map[string]string{"theme.json": manifest, "layouts/base.html": "x"}
	if shot != "" {
		f[shot] = string(img)
	}
	return f
}

func zipFile(t *testing.T, files map[string]string) (path, sum string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, b := range files {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(b))
	}
	zw.Close()
	h := sha256.Sum256(buf.Bytes())
	path = filepath.Join(t.TempDir(), "a.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path, hex.EncodeToString(h[:])
}

func emptyDir(t *testing.T, d string) {
	t.Helper()
	if es, _ := os.ReadDir(d); len(es) != 0 {
		t.Errorf("%s must stay empty, holds %d entries", d, len(es))
	}
}

func TestThemeCheck(t *testing.T) {
	png := testPNG(t)
	good := themeFiles(t, "sunrise", "assets/shot.png", png)
	zp, sum := zipFile(t, good)
	pluginDir := writeDir(t, map[string]string{"plugin.json": `{"name":"hello","version":"1.0.0","sdk":"^0.7"}`, "plugin.wasm": "\x00asm"})
	dir := writeDir(t, good)

	// a packed .hmp to re-read
	hmp := filepath.Join(t.TempDir(), "s.hmp")
	if err := runPack(packages.KindTheme, []string{dir, "--out", hmp}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	noShot := writeDir(t, themeFiles(t, "plain", "", nil))
	def := writeDir(t, themeFiles(t, "default", "assets/shot.png", png))

	cases := []struct {
		name string
		args []string
		want string // error substring, "" for ok
	}{
		{"dir ok", []string{dir}, ""},
		{"dir registry ok", []string{dir, "--registry", "--expect-name", "sunrise"}, ""},
		{"archive ok", []string{"--archive", zp, "--sha256", sum, "--registry"}, ""},
		{"package reread", []string{"--package", hmp, "--registry"}, ""},
		{"sha mismatch", []string{"--archive", zp, "--sha256", strings.Repeat("0", 64)}, "sha256"},
		{"sha not hex", []string{"--archive", zp, "--sha256", "ABC"}, "64 lowercase hex"},
		{"archive without sha", []string{"--archive", zp}, "go together"},
		{"two sources", []string{dir, "--package", hmp}, "exactly one"},
		{"no source", nil, "exactly one"},
		{"registry without screenshot", []string{noShot, "--registry"}, "screenshot"},
		{"no screenshot fine outside registry", []string{noShot}, ""},
		{"default reserved", []string{def, "--registry"}, "default"},
		{"expect-name mismatch", []string{dir, "--expect-name", "other"}, "expected"},
		{"wrong kind", []string{pluginDir}, "not a theme"},
		{"screenshot-out needs registry", []string{dir, "--screenshot-out", t.TempDir()}, "needs --registry"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out bytes.Buffer
			err := runThemeCheck(c.args, &out)
			if c.want == "" {
				if err != nil || !strings.HasPrefix(out.String(), "ok: theme ") {
					t.Fatalf("err %v out %q", err, out.String())
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error with %q, got %v", c.want, err)
			}
			if out.Len() != 0 {
				t.Errorf("a refusal prints nothing: %q", out.String())
			}
		})
	}
}

func TestThemeCheckScreenshotOut(t *testing.T) {
	for _, c := range []struct {
		shot string
		img  []byte
		ext  string
	}{{"assets/shot.png", testPNG(t), ".png"}, {"assets/s.webp", testWebP(1280, 720), ".webp"}} {
		dir := writeDir(t, themeFiles(t, "sunrise", c.shot, c.img))
		dest := t.TempDir()
		var out bytes.Buffer
		if err := runThemeCheck([]string{dir, "--registry", "--screenshot-out", dest}, &out); err != nil {
			t.Fatal(err)
		}
		if want := "screenshot: sunrise" + c.ext + "\n"; !strings.HasSuffix(out.String(), want) {
			t.Errorf("stdout %q lacks %q", out.String(), want)
		}
		if got, _ := os.ReadFile(filepath.Join(dest, "sunrise"+c.ext)); !bytes.Equal(got, c.img) {
			t.Errorf("%s: screenshot not written intact", c.ext)
		}
	}
}

func TestThemeCheckRefusalWritesNothing(t *testing.T) {
	dest := t.TempDir()
	noShot := writeDir(t, themeFiles(t, "plain", "", nil))
	if err := runThemeCheck([]string{noShot, "--registry", "--screenshot-out", dest}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected refusal")
	}
	bad := writeDir(t, themeFiles(t, "bad", "assets/shot.png", []byte("not an image")))
	if err := runThemeCheck([]string{bad, "--registry", "--screenshot-out", dest}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected refusal")
	}
	emptyDir(t, dest)
}

func TestThemePackFromArchiveEqualsDirPack(t *testing.T) {
	files := themeFiles(t, "sunrise", "assets/shot.png", testPNG(t))
	files["layouts/page.html"] = "y"
	dir := writeDir(t, files)
	zp, sum := zipFile(t, files)
	keys := t.TempDir()
	if err := runKeysGenerate([]string{"--dir", keys, "--name", "k"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(keys, "k.key")
	fromDir, fromZip, fromHmp := filepath.Join(t.TempDir(), "d.hmp"), filepath.Join(t.TempDir(), "z.hmp"), filepath.Join(t.TempDir(), "h.hmp")
	shots := t.TempDir()
	var out bytes.Buffer
	if err := runPack(packages.KindTheme, []string{dir, "--key", key, "--out", fromDir}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := runPack(packages.KindTheme, []string{"--archive", zp, "--sha256", sum, "--registry", "--expect-name", "sunrise", "--screenshot-out", shots, "--key", key, "--out", fromZip}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "screenshot: sunrise.png\n") {
		t.Errorf("stdout:\n%s", out.String())
	}
	if err := runPack(packages.KindTheme, []string{"--package", fromDir, "--key", key, "--out", fromHmp}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(fromDir)
	for _, f := range []string{fromZip, fromHmp} {
		if b, _ := os.ReadFile(f); !bytes.Equal(a, b) {
			t.Errorf("%s differs from the dir pack", f)
		}
	}
	if _, err := os.Stat(filepath.Join(shots, "sunrise.png")); err != nil {
		t.Error(err)
	}
}

func TestThemePackRefusalWritesNothing(t *testing.T) {
	files := themeFiles(t, "plain", "", nil)
	zp, sum := zipFile(t, files)
	out := filepath.Join(t.TempDir(), "x.hmp")
	if err := runPack(packages.KindTheme, []string{"--archive", zp, "--sha256", sum, "--registry", "--out", out}, &bytes.Buffer{}); err == nil {
		t.Fatal("a registry pack without screenshot must be refused")
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the .hmp was written despite the refusal")
	}
}

func TestPluginPackTakesNoThemeFlags(t *testing.T) {
	if err := runPack(packages.KindPlugin, []string{"d", "--registry"}, &bytes.Buffer{}); err == nil {
		t.Error("--registry is a theme flag")
	}
}

func TestThemeCheckRegistryRefusesInvalidScreenshots(t *testing.T) {
	for name, c := range map[string]struct {
		shot string
		data []byte
	}{
		"not under assets": {"screenshot.png", testPNG(t)},
		"missing file":     {"assets/nope.png", nil},
		"not an image":     {"assets/shot.png", []byte("not an image")},
	} {
		files := themeFiles(t, "bad", c.shot, c.data)
		if c.data == nil {
			delete(files, c.shot)
		}
		dir := writeDir(t, files)
		if err := runThemeCheck([]string{dir, "--registry"}, &bytes.Buffer{}); err == nil {
			t.Errorf("%s: --registry accepted it", name)
		}
		if err := runThemeCheck([]string{dir}, &bytes.Buffer{}); err != nil {
			t.Errorf("%s: plain check refused: %v", name, err)
		}
	}
}

func TestThemeCheckRefusesInvalidMenus(t *testing.T) {
	var many, items strings.Builder
	for i := 0; i < 13; i++ {
		if i > 0 {
			many.WriteString(",")
		}
		fmt.Fprintf(&many, `"loc%d":{}`, i)
	}
	for i := 0; i < 25; i++ {
		if i > 0 {
			items.WriteString(",")
		}
		items.WriteString(`{"label":"a","url":"/a"}`)
	}
	for name, c := range map[string]struct{ menus, want string }{
		"bad location":    {`{"Bad Name":{}}`, "menus: location"},
		"13 locations":    {"{" + many.String() + "}", "menus"},
		"25 items":        {`{"follow":{"default":[` + items.String() + `]}}`, "menus.follow"},
		"javascript url":  {`{"follow":{"default":[{"label":"a","url":"javascript:alert(1)"}]}}`, "menus.follow"},
		"url and archive": {`{"follow":{"default":[{"label":"a","url":"/a","archive":"post"}]}}`, "menus.follow"},
		"unknown key":     {`{"follow":{"bogus":1}}`, "menus.follow"},
	} {
		files := themeFiles(t, "bad", "assets/shot.png", testPNG(t))
		files["theme.json"] = `{"name":"bad","version":"1.0.0","screenshot":"assets/shot.png","menus":` + c.menus + `}`
		dir := writeDir(t, files)
		for _, args := range [][]string{{dir}, {dir, "--registry"}} {
			err := runThemeCheck(args, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s %v: err = %v, want it to contain %q", name, args, err, c.want)
			}
		}
	}
	files := themeFiles(t, "good", "assets/shot.png", testPNG(t))
	files["theme.json"] = `{"name":"good","version":"1.0.0","screenshot":"assets/shot.png","menus":{"follow":{"title":"Follow","default":[{"label":"Blog","archive":"post"}]}}}`
	dir := writeDir(t, files)
	for _, args := range [][]string{{dir}, {dir, "--registry"}} {
		if err := runThemeCheck(args, &bytes.Buffer{}); err != nil {
			t.Errorf("valid menus %v: %v", args, err)
		}
	}
}

func TestThemeCheckRefusesInvalidStrings(t *testing.T) {
	files := themeFiles(t, "bad", "assets/shot.png", testPNG(t))
	files["theme.json"] = `{"name":"bad","version":"1.0.0","strings":{"search":"<b>Search</b>"}}`
	dir := writeDir(t, files)
	err := runThemeCheck([]string{dir}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), `string "search"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestThemeCheckRefusesInvalidCSPHosts(t *testing.T) {
	nine := `"a1.example.com","a2.example.com","a3.example.com","a4.example.com","a5.example.com","a6.example.com","a7.example.com","a8.example.com","a9.example.com"`
	for name, c := range map[string]struct{ csp, want string }{
		"scheme":     {`{"fontHosts":["http://fonts.example.com"]}`, "csp.fontHosts"},
		"path":       {`{"fontHosts":["fonts.example.com/a"]}`, "csp.fontHosts"},
		"port":       {`{"fontHosts":["fonts.example.com:8443"]}`, "csp.fontHosts"},
		"ip":         {`{"fontHosts":["10.0.0.1"]}`, "csp.fontHosts"},
		"wildcard":   {`{"fontHosts":["*.example.com"]}`, "csp.fontHosts"},
		"nine":       {`{"fontHosts":[` + nine + `]}`, "csp.fontHosts"},
		"non-string": {`{"fontHosts":[1]}`, "csp.fontHosts"},
		"not a list": {`{"fontHosts":"fonts.example.com"}`, "csp.fontHosts"},
		"duplicate":  {`{"fontHosts":["fonts.example.com","https://fonts.example.com"]}`, "csp.fontHosts"},
		"style":      {`{"styleHosts":["http://fonts.example.com"]}`, "csp.styleHosts"},
		"style dup":  {`{"styleHosts":["a.example.com","a.example.com"]}`, "csp.styleHosts"},
		"style list": {`{"styleHosts":{}}`, "csp.styleHosts"},
	} {
		files := themeFiles(t, "bad", "", nil)
		files["theme.json"] = `{"name":"bad","version":"1.0.0","csp":` + c.csp + `}`
		dir := writeDir(t, files)
		err := runThemeCheck([]string{dir}, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s check: err = %v, want it to contain %q", name, err, c.want)
		}
		out := filepath.Join(t.TempDir(), "x.hmp")
		err = runPack(packages.KindTheme, []string{dir, "--expect-name", "bad", "--out", out}, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s pack: err = %v, want it to contain %q", name, err, c.want)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: the .hmp was written despite the refusal", name)
		}
	}
	files := themeFiles(t, "good", "", nil)
	files["theme.json"] = `{"name":"good","version":"1.0.0","csp":{"fontHosts":["fonts.gstatic.com"],"styleHosts":["https://fonts.googleapis.com"]}}`
	if err := runThemeCheck([]string{writeDir(t, files)}, &bytes.Buffer{}); err != nil {
		t.Errorf("valid hosts: %v", err)
	}
}

func TestThemeCheckWarnsBlockedFontURLs(t *testing.T) {
	const fontLine = "warning: " + "assets/css/site.css: font URL https://fonts.gstatic.com/s/inter/v13/x.woff2 is blocked by the page policy (font-src 'self'). Self-host the file under assets/fonts/, or list its host in theme.json csp.fontHosts.\n"
	const styleLine = "warning: " + "layouts/base.html: stylesheet https://fonts.googleapis.com/css2?family=Inter is blocked by the page policy (style-src 'self'). Self-host it under assets/fonts/, or list its host in theme.json csp.styleHosts.\n"
	build := func(manifest string) map[string]string {
		files := themeFiles(t, "mytheme", "assets/shot.png", testPNG(t))
		files["theme.json"] = manifest
		files["assets/css/site.css"] = `@font-face{font-family:I;src:url(https://fonts.gstatic.com/s/inter/v13/x.woff2)}`
		files["layouts/base.html"] = `<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter">`
		return files
	}
	var out bytes.Buffer
	dir := writeDir(t, build(`{"name":"mytheme","version":"1.0.0"}`))
	if err := runThemeCheck([]string{dir}, &out); err != nil {
		t.Fatalf("warnings must not fail the check: %v", err)
	}
	if want := fontLine + styleLine + "ok: theme mytheme v1.0.0\n"; out.String() != want {
		t.Errorf("output:\n%q\nwant:\n%q", out.String(), want)
	}

	declared := `{"name":"mytheme","version":"1.0.0","csp":{"fontHosts":["fonts.gstatic.com"],"styleHosts":["fonts.googleapis.com"]}}`
	out.Reset()
	if err := runThemeCheck([]string{writeDir(t, build(declared))}, &out); err != nil {
		t.Fatal(err)
	}
	if want := "ok: theme mytheme v1.0.0\n"; out.String() != want {
		t.Errorf("declared hosts: output %q, want %q", out.String(), want)
	}

	withShot := `{"name":"mytheme","version":"1.0.0","screenshot":"assets/shot.png"}`
	out.Reset()
	if err := runThemeCheck([]string{writeDir(t, build(withShot)), "--registry", "--screenshot-out", t.TempDir()}, &out); err != nil {
		t.Fatal(err)
	}
	if want := fontLine + styleLine + "ok: theme mytheme v1.0.0\nscreenshot: mytheme.png\n"; out.String() != want {
		t.Errorf("registry output:\n%q\nwant:\n%q", out.String(), want)
	}
}

// themeMistakes is a theme with one of each silent template mistake.
func themeMistakes(t *testing.T) map[string]string {
	files := themeFiles(t, "mytheme", "", nil)
	files["assets/site.css"] = "a{}"
	files["assets/css/x/y.css"] = "a{}"
	files["schemas/hero.json"] = `{"properties":{"heading":{},"subtitle":{},"cta":{}}}`
	files["sections/posts.html"] = "{{define \"section-posts\"}}\n{{$r := query (dict \"schema\" \"post\")}}\n{{range $r}}{{.Title}}{{end}}\n{{end}}"
	files["sections/hero.html"] = "{{define \"section-hero\"}}\n<{{$tag}}>{{.Content.heading}}</{{$tag}}>\n{{.Content.subtitel}}\n{{.Page.Slug}}\n{{end}}"
	return files
}

func TestThemeCheckWarnings(t *testing.T) {
	var out bytes.Buffer
	if err := runThemeCheck([]string{writeDir(t, themeMistakes(t))}, &out); err != nil {
		t.Fatalf("warnings must not fail the check: %v", err)
	}
	const dyn = " is escaped as text, not rendered as an element. Use `{{heading $level .Content.title}}`.\n"
	want := "warning: assets/css/x/y.css: not bundled; only assets/css/*.css and assets/css/sections/*.css are. Move it to assets/css/ to bundle it, or link it with {{asset ...}}.\n" +
		"warning: assets/site.css: not bundled; only assets/css/*.css and assets/css/sections/*.css are. Move it to assets/css/ to bundle it, or link it with {{asset ...}}.\n" +
		"warning: sections/hero.html:2: dynamic tag name `<{{$tag}}>`" + dyn +
		"warning: sections/hero.html:2: dynamic tag name `</{{$tag}}>`" + dyn +
		"warning: sections/hero.html:3: .Content.subtitel is not a field of schemas/hero.json; it renders nothing. Known: cta, heading, subtitle.\n" +
		"warning: sections/hero.html:4: .Page.Slug is not a field of a section's .Page. Known: Forms, Path, Submitted, FormError, PageNum, Params, Strings, Localizer, Links, Site, Kind.\n" +
		"warning: sections/posts.html:3: range over a query result; a query returns {Items, Total, Page, Pages, Limit}. Use `range $r.Items`.\n" +
		"ok: theme mytheme v1.0.0\n"
	if out.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestThemeTemplateWarningsDefaultTheme(t *testing.T) {
	files := map[string][]byte{}
	err := fs.WalkDir(render.DefaultFS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(render.DefaultFS(), p)
		files[p] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := themeTemplateWarnings(files); got != nil {
		t.Errorf("the default theme must be clean, got:\n%s", strings.Join(got, "\n"))
	}
}
