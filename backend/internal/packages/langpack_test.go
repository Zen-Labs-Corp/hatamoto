package packages

import (
	"archive/zip"
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func lpManifest(tag, version string, format int) string {
	return fmt.Sprintf(`{"tag":%q,"version":%q,"format":%d}`, tag, version, format)
}

func lpCatalog(scope, locale string, format int, entries string) string {
	return fmt.Sprintf(`{"format":%d,"scope":%q,"locale":%q,"entries":[%s]}`, format, scope, locale, entries)
}

func lpEntry(id, text string) string { return fmt.Sprintf(`{"id":%q,"text":%q}`, id, text) }

// lpFiles is a small valid pack for tag en-XA; tests change one part of it.
func lpFiles() map[string][]byte {
	return map[string][]byte{
		LanguagePackManifest:  []byte(lpManifest("en-XA", "1.0.0", 1)),
		"catalog/public.json": []byte(lpCatalog("public", "en-XA", 1, lpEntry("core.test.a", "A"))),
	}
}

// lpWith builds the archive with rawZip, because PackFiles refuses a bad pack
// itself.
func lpWith(t testing.TB, change func(map[string][]byte)) []byte {
	t.Helper()
	files := lpFiles()
	change(files)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	var hs []*zip.FileHeader
	for _, name := range names {
		hs = append(hs, hdr(name, string(files[name])))
	}
	return rawZip(t, hs...)
}

func signedPack(t testing.TB, tag string, k Key) ([]byte, i18n.PackFile) {
	t.Helper()
	pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, tag, i18ntest.Pseudo)
	files, err := i18ntest.Files(tag, "1.0.0", i18n.FormatMax, &pub)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := PackFiles(files, &k)
	if err != nil {
		t.Fatal(err)
	}
	return raw, pub
}

// withTag gives a pack whose manifest tag and catalog locale are tag.
func withTag(tag string) func(map[string][]byte) {
	return func(f map[string][]byte) {
		f[LanguagePackManifest] = []byte(lpManifest(tag, "1.0.0", 1))
		f["catalog/public.json"] = []byte(lpCatalog("public", tag, 1, lpEntry("core.test.a", "A")))
	}
}

func TestLanguagePackParses(t *testing.T) {
	k := newKey(t)
	raw, pub := signedPack(t, i18ntest.PseudoTag, k)
	p, err := Parse(raw, DefaultLimits)
	if err != nil || p.Kind != KindLanguagePack || p.Name != "en-xa" || p.Version != "1.0.0" || p.Signature == nil {
		t.Fatalf("pseudo pack: %+v, %v", p, err)
	}
	lp, err := p.LanguagePack()
	if err != nil || lp.Tag != "en-XA" || lp.Format != i18n.FormatMax || lp.Admin != nil || lp.Public == nil || len(lp.Public.Entries) != len(pub.Entries) {
		t.Fatalf("LanguagePack = %+v, %v", lp, err)
	}
	if _, err := ParseNew(raw, DefaultLimits); err != nil {
		t.Fatalf("ParseNew: %v", err)
	}
	if _, err := (&Package{Kind: KindPlugin}).LanguagePack(); err == nil {
		t.Error("LanguagePack of a plugin did not fail")
	}

	raw, _ = signedPack(t, i18ntest.MirroredTag, k)
	if p, err = Parse(raw, DefaultLimits); err != nil || p.Name != "en-arab-xb" || !i18n.IsRTL(i18ntest.MirroredTag) {
		t.Fatalf("mirrored pack: %+v, %v", p, err)
	}

	for name, change := range map[string]func(map[string][]byte){
		"admin only": func(f map[string][]byte) {
			delete(f, "catalog/public.json")
			f["catalog/admin.json"] = []byte(lpCatalog("admin", "en-XA", 1, lpEntry("core.test.a", "A")))
		},
		"both": func(f map[string][]byte) {
			f["catalog/admin.json"] = []byte(lpCatalog("admin", "en-XA", 1, lpEntry("core.test.a", "A")))
		},
		"ampersand": func(f map[string][]byte) {
			f["catalog/public.json"] = []byte(lpCatalog("public", "en-XA", 1, lpEntry("core.test.a", "A & B")))
		},
		"unknown id": func(f map[string][]byte) {
			f["catalog/public.json"] = []byte(lpCatalog("public", "en-XA", 1, lpEntry("core.nothing.here", "A")))
		},
		"variant":                   withTag("de-CH-1996"),
		"numeric area":              withTag("es-419"),
		"region":                    withTag("fr-CA"),
		"script and private region": withTag("en-Arab-XB"),
		"three letter language": func(f map[string][]byte) {
			f[LanguagePackManifest] = []byte(lpManifest("fil", "1.0.0", 1))
			f["catalog/public.json"] = []byte(lpCatalog("public", "fil", 1, lpEntry("core.test.a", "A")))
		},
	} {
		if _, err := Parse(lpWith(t, change), DefaultLimits); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLanguagePackRefusals(t *testing.T) {
	longTag := "en-" + strings.Repeat("a", 38) // over the 35 character cap of a language tag
	textCatalog := func(text string) func(map[string][]byte) {
		return func(f map[string][]byte) {
			f["catalog/public.json"] = []byte(lpCatalog("public", "en-XA", 1, lpEntry("core.test.a", text)))
		}
	}
	manifest := func(m string) func(map[string][]byte) {
		return func(f map[string][]byte) { f[LanguagePackManifest] = []byte(m) }
	}
	for _, tc := range []struct {
		name   string
		change func(map[string][]byte)
		want   string
	}{
		{"unknown member", manifest(`{"tag":"en-XA","version":"1.0.0","format":1,"name":"x"}`), "language-pack.json"},
		{"duplicate member", manifest(`{"tag":"en-XA","tag":"en-XA","version":"1.0.0","format":1}`), "language-pack.json"},
		{"trailing data", manifest(lpManifest("en-XA", "1.0.0", 1) + ` {}`), "language-pack.json"},
		{"empty tag", manifest(lpManifest("", "1.0.0", 1)), "tag"},
		{"underscore tag", manifest(lpManifest("fr_ca", "1.0.0", 1)), `want "fr-CA"`},
		{"upper tag", manifest(lpManifest("FR", "1.0.0", 1)), "not canonical"},
		{"lower region", manifest(lpManifest("en-xa", "1.0.0", 1)), "not canonical"},
		{"private use tag", manifest(lpManifest("x-foo", "1.0.0", 1)), "language"},
		{"undetermined tag", manifest(lpManifest("und", "1.0.0", 1)), "language"},
		{"long tag", manifest(lpManifest(longTag, "1.0.0", 1)), "is not a language tag"},
		{"private use subtag", withTag("fr-x-foo"), "extension or private-use"},
		{"unicode extension", withTag("fr-FR-u-nu-latn"), "extension or private-use"},
		{"transform extension", withTag("fr-t-en"), "extension or private-use"},
		{"core english", withTag("en"), "English is not replaced"},
		{"core english region", withTag("en-GB"), "English is not replaced"},
		{"core english script", withTag("en-Latn"), "English is not replaced"},
		{"core english in use region XK", withTag("en-XK"), "English is not replaced"},
		{"core english in use region QO", withTag("en-QO"), "English is not replaced"},
		{"short version", manifest(lpManifest("en-XA", "1.0", 1)), "not semver"},
		{"second manifest", func(f map[string][]byte) { f[PluginManifest] = []byte(pluginJSON) }, "exactly one of"},
		{"theme manifest", func(f map[string][]byte) { f[ThemeManifest] = []byte(themeJSON) }, "exactly one of"},
		{"kit manifest", func(f map[string][]byte) { f[KitManifest] = []byte(kitExampleJSON) }, "exactly one of"},
		{"other directory", func(f map[string][]byte) { f["assets/a.css"] = []byte("a{}") }, "holds only catalog/"},
		{"other catalog file", func(f map[string][]byte) { f["catalog/other.json"] = []byte("{}") }, "catalog/other.json"},
		{"nested catalog", func(f map[string][]byte) { f["catalog/sub/public.json"] = []byte("{}") }, "catalog/sub/public.json"},
		{"wasm", func(f map[string][]byte) { f[PluginWasm] = []byte("\x00asm\x01\x00\x00\x00") }, "cannot hold plugin.wasm"},
		{"no catalog", func(f map[string][]byte) { delete(f, "catalog/public.json") }, "needs catalog/public.json"},
		{"locale differs", func(f map[string][]byte) {
			f["catalog/public.json"] = []byte(lpCatalog("public", "fr", 1, lpEntry("core.test.a", "A")))
		}, "locale"},
		{"scope differs", func(f map[string][]byte) {
			f["catalog/public.json"] = []byte(lpCatalog("admin", "en-XA", 1, lpEntry("core.test.a", "A")))
		}, "scope"},
		{"catalog format 2", func(f map[string][]byte) {
			f["catalog/public.json"] = []byte(lpCatalog("public", "en-XA", 2, lpEntry("core.test.a", "A")))
		}, "catalog/public.json: catalog format 2"},
		{"less than", textCatalog("a<b"), "catalog/public.json:"},
		{"greater than", textCatalog("a>b"), "catalog/public.json:"},
		{"control byte", textCatalog("a\u0007b"), "catalog/public.json:"},
		{"long text", textCatalog(strings.Repeat("a", 1001)), "catalog/public.json:"},
		{"bad id", func(f map[string][]byte) {
			f["catalog/public.json"] = []byte(lpCatalog("public", "en-XA", 1, lpEntry("Bad ID", "A")))
		}, "catalog/public.json:"},
	} {
		t.Run(tc.name, func(t *testing.T) { mustRefuse(t, lpWith(t, tc.change), tc.want) })
	}
}

func TestLanguagePackFormatError(t *testing.T) {
	raw := lpWith(t, func(f map[string][]byte) { f[LanguagePackManifest] = []byte(lpManifest("en-XA", "1.0.0", 2)) })
	_, err := Parse(raw, DefaultLimits)
	var fe *i18n.FormatError
	if !errors.As(err, &fe) || fe.Got != 2 || fe.Min != i18n.FormatMin || fe.Max != i18n.FormatMax {
		t.Fatalf("err = %v, want a FormatError for 2", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "2") || !strings.Contains(msg, "1") {
		t.Fatalf("message %q does not name both numbers", msg)
	}
}

func lpEntries(from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		if i > from {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"id":"core.test.e%d","text":"t"}`, i)
	}
	return b.String()
}

func TestLanguagePackLimits(t *testing.T) {
	pack := func(pub, admin int) []byte {
		return lpWith(t, func(f map[string][]byte) {
			f["catalog/public.json"] = []byte(lpCatalog("public", "en-XA", 1, lpEntries(0, pub)))
			if admin > 0 {
				f["catalog/admin.json"] = []byte(lpCatalog("admin", "en-XA", 1, lpEntries(0, admin)))
			}
		})
	}
	if _, err := Parse(pack(i18n.PackMaxEntries, 0), DefaultLimits); err != nil {
		t.Fatalf("20000 entries: %v", err)
	}
	mustRefuse(t, pack(10001, 10000), "at most 20000 entries")

	// Stored, so the ratio rule cannot fire before the size rule.
	pad := strings.Repeat(" ", i18n.PackMaxBytes)
	big := lpCatalog("public", "en-XA", 1, lpEntry("core.test.a", "A")) + pad
	raw := rawZip(t,
		&zip.FileHeader{Name: LanguagePackManifest, Method: zip.Store, Comment: lpManifest("en-XA", "1.0.0", 1)},
		&zip.FileHeader{Name: "catalog/public.json", Method: zip.Store, Comment: big})
	mustRefuse(t, raw, "larger than")

	// Under the archive cap but over the pack cap once inflated: two files.
	// Hex of random bytes deflates to about half, so the archive stays small.
	rnd := make([]byte, i18n.PackMaxBytes/4+1)
	_, _ = rand.New(rand.NewSource(1)).Read(rnd)
	half := hex.EncodeToString(rnd)
	raw = rawZip(t,
		hdr(LanguagePackManifest, lpManifest("en-XA", "1.0.0", 1)),
		hdr("catalog/public.json", half),
		hdr("catalog/admin.json", half))
	mustRefuse(t, raw, "expands to more than")
}

func TestCatalogDirStillRefusedForOtherKinds(t *testing.T) {
	for name, files := range map[string]map[string][]byte{"plugin": pluginFiles(), "theme": themeFiles()} {
		files["catalog/x.json"] = []byte("{}")
		var hs []*zip.FileHeader
		for n, b := range files {
			hs = append(hs, hdr(n, string(b)))
		}
		_, err := Parse(rawZip(t, hs...), DefaultLimits)
		if err == nil || err.Error() != "package: catalog/x.json: not in a directory a package may hold" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	for _, d := range PackTopDirs() {
		if d == catalogDir {
			t.Error("PackTopDirs lists catalog")
		}
	}
}

func writeLangDir(t *testing.T, extra map[string]string) string {
	t.Helper()
	pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)
	files, err := i18ntest.Files(i18ntest.PseudoTag, "1.0.0", i18n.FormatMax, &pub)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, b := range files {
		writeTestFile(t, dir, name, string(b))
	}
	for name, b := range extra {
		writeTestFile(t, dir, name, b)
	}
	return dir
}

func writeTestFile(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func zipNames(t *testing.T, raw []byte) []string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	slices.Sort(names)
	return names
}

func TestPackDirLanguagePack(t *testing.T) {
	dir := writeLangDir(t, map[string]string{"README.md": "x", ".git/x": "y"})
	raw, err := PackDir(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParseNew(raw, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != KindLanguagePack || p.Name != "en-xa" {
		t.Errorf("kind %q name %q", p.Kind, p.Name)
	}
	if got := zipNames(t, raw); !slices.Equal(got, []string{"catalog/public.json", LanguagePackManifest}) {
		t.Errorf("archive holds %v", got)
	}
}

func TestPackDirLanguagePackRefusesLink(t *testing.T) {
	dir := writeLangDir(t, nil)
	if err := os.Remove(filepath.Join(dir, "catalog/public.json")); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "p.json")
	writeTestFile(t, filepath.Dir(target), filepath.Base(target), "{}")
	if err := os.Symlink(target, filepath.Join(dir, "catalog/public.json")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if _, err := PackDir(dir, nil); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a linked catalog: %v", err)
	}
}

func TestPackDirSkipsStrayLanguageManifest(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "plugin.json", `{"name":"hello","version":"1.0.0","sdk":"^0.7"}`)
	writeTestFile(t, dir, "plugin.wasm", "\x00asm")
	writeTestFile(t, dir, LanguagePackManifest, lpManifest("en-XA", "1.0.0", 1))
	raw, err := PackDir(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParseNew(raw, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != KindPlugin || p.Has(LanguagePackManifest) {
		t.Errorf("kind %q, stray manifest packed: %v", p.Kind, p.Has(LanguagePackManifest))
	}
}
