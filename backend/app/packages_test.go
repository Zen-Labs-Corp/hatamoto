package app

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/packages"
)

func TestParseArgsRoutesPackageCommands(t *testing.T) {
	for _, args := range [][]string{{"keys", "generate"}, {"theme", "pack", "d"}, {"theme", "check", "d"}, {"plugin", "pack", "d"}, {"plugin", "pack", "--list-dirs"}, {"theme", "dev", "d"}, {"package", "install", "f"}, {"package", "remove", "language-pack", "fr"}, {"registry", "page", "f"}, {"registry", "index", "d"}} {
		if cmd, err := parseArgs(args); err != nil || cmd != cmdPackages {
			t.Errorf("%v: %v %v", args, cmd, err)
		}
	}
	if _, err := parseArgs([]string{"theme"}); err == nil {
		t.Error("`theme` alone is not a command")
	}
}

func writeDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestKeysGenerateThenPackSignedTheme(t *testing.T) {
	keys := t.TempDir()
	var out bytes.Buffer
	if err := runKeysGenerate([]string{"--dir", keys, "--name", "me"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "HATAMOTO_TRUSTED_KEYS=") {
		t.Errorf("output must say how to trust the key:\n%s", out.String())
	}
	if fi, err := os.Stat(filepath.Join(keys, "me.key")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("secret key mode: %v %v", fi, err)
	}
	if err := runKeysGenerate([]string{"--dir", keys, "--name", "me"}, &out); err == nil {
		t.Error("an existing key must not be overwritten")
	}
	if pub, _ := os.ReadFile(filepath.Join(keys, "me.pub")); strings.Contains(string(pub), "private") {
		t.Error("the public key file must not hold the secret")
	}

	theme := writeDir(t, map[string]string{
		"theme.json": `{"name":"sunrise","version":"1.0.0"}`, "layouts/base.html": "x", ".git/config": "secret", "node_modules/a/b.js": "x", "notes.txt": "x",
	})
	outFile := filepath.Join(t.TempDir(), "sunrise.hmp")
	out.Reset()
	if err := runPack(packages.KindTheme, []string{theme, "--key", filepath.Join(keys, "me.key"), "--out", outFile}, &out); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(outFile)
	p, err := packages.Parse(raw, packages.DefaultLimits)
	if err != nil || p.Signature == nil {
		t.Fatalf("parse: %v %+v", err, p)
	}
	pubJSON, _ := os.ReadFile(filepath.Join(keys, "me.pub"))
	var k packages.Key
	if err := jsonx.Unmarshal(pubJSON, &k); err != nil {
		t.Fatal(err)
	}
	pub, _ := k.PublicKey()
	ts := packages.TrustSet{}
	ts.Add(pub)
	if err := ts.Verify(p); err != nil {
		t.Fatalf("the packed theme must verify against the public key: %v", err)
	}
	for _, leaked := range []string{".git/config", "node_modules/a/b.js", "notes.txt"} {
		if p.Has(leaked) {
			t.Errorf("%s was packed", leaked)
		}
	}
}

func TestPackRefusesTheWrongKindAndWarnsWhenUnsigned(t *testing.T) {
	plugin := writeDir(t, map[string]string{"plugin.json": `{"name":"hello","version":"1.0.0","sdk":"^0.7"}`, "plugin.wasm": "\x00asm"})
	var out bytes.Buffer
	if err := runPack(packages.KindTheme, []string{plugin, "--out", filepath.Join(t.TempDir(), "x.hmp")}, &out); err == nil || !strings.Contains(err.Error(), "plugin pack") {
		t.Errorf("a plugin dir through `theme pack`: %v", err)
	}
	out.Reset()
	if err := runPack(packages.KindPlugin, []string{plugin, "--out", filepath.Join(t.TempDir(), "hello.hmp")}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "UNSIGNED") {
		t.Errorf("an unsigned pack must say so:\n%s", out.String())
	}
}

func TestDirFingerprintChangesWithContent(t *testing.T) {
	dir := writeDir(t, map[string]string{"a.txt": "1"})
	before := dirFingerprint(dir)
	if before != dirFingerprint(dir) {
		t.Fatal("fingerprint must be stable")
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("22"), 0o644); err != nil {
		t.Fatal(err)
	}
	if dirFingerprint(dir) == before {
		t.Error("a changed file must change the fingerprint")
	}
}

func TestPackTagPackPrintsSummaryAndRefusesBadDeclaration(t *testing.T) {
	const manifest = `{"name":"acme","version":"1.0.0","sdk":"^0.11"}`
	const decl = `{"name":"Acme","id":{"label":"Site ID","pattern":"^[0-9]{4,9}$"},"script":"https://cdn.acme.example/{id}.js","hosts":["cdn.acme.example","*.acme.example"],"category":"analytics"}`
	dir := writeDir(t, map[string]string{"plugin.json": manifest, "tags/acme.json": decl})
	var out bytes.Buffer
	if err := runPack(packages.KindPlugin, []string{dir, "--out", filepath.Join(t.TempDir(), "acme.hmp")}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "(1 tag: acme, hosts 2, category analytics)") {
		t.Errorf("summary missing:\n%s", out.String())
	}
	bad := writeDir(t, map[string]string{"plugin.json": manifest, "tags/acme.json": strings.Replace(decl, "analytics", "necessary", 1)})
	err := runPack(packages.KindPlugin, []string{bad, "--out", filepath.Join(t.TempDir(), "x.hmp")}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "tags/acme.json: category must be one of") {
		t.Errorf("bad declaration packed: %v", err)
	}
}

func TestPluginPackListDirs(t *testing.T) {
	t.Chdir(t.TempDir())
	var out bytes.Buffer
	if err := runPack(packages.KindPlugin, []string{"--list-dirs"}, &out); err != nil {
		t.Fatal(err)
	}
	if want := strings.Join(packages.PackTopDirs(), "\n") + "\n"; out.String() != want {
		t.Errorf("out = %q, want %q", out.String(), want)
	}
	if ents, _ := os.ReadDir("."); len(ents) != 0 {
		t.Errorf("--list-dirs wrote files: %v", ents)
	}
	err := runPack(packages.KindPlugin, []string{"d", "--list-dirs"}, &out)
	if err == nil || !strings.Contains(err.Error(), "--list-dirs") {
		t.Errorf("positional with --list-dirs: %v", err)
	}
}

func TestPackageRemoveUsage(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	for _, args := range [][]string{nil, {"language-pack"}, {"plugin", "x"}, {"language-pack", "fr", "extra"}} {
		err := runPackageRemove(context.Background(), args, slog.New(slog.DiscardHandler), &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "usage: hatamoto package remove language-pack <tag>") {
			t.Errorf("%v: err = %v, want the usage error", args, err)
		}
	}
}

func TestPluginPackOfLanguagePackDirNamesI18nPack(t *testing.T) {
	dir := checkPackDir(t, false, nil)
	var out bytes.Buffer
	err := runPack(packages.KindPlugin, []string{dir, "--out", filepath.Join(t.TempDir(), "x.hmp")}, &out)
	if err == nil || !strings.Contains(err.Error(), "use `hatamoto i18n pack`") {
		t.Errorf("a language pack dir through `plugin pack`: %v", err)
	}
}

func TestPackCommand(t *testing.T) {
	for k, want := range map[packages.Kind]string{
		packages.KindLanguagePack: "hatamoto i18n pack",
		packages.KindKit:          "hatamoto kit pack",
		packages.KindPlugin:       "hatamoto plugin pack",
	} {
		if got := packCommand(k); got != want {
			t.Errorf("packCommand(%s) = %q, want %q", k, got, want)
		}
	}
}

func TestI18nPackRefusesListDirs(t *testing.T) {
	var out bytes.Buffer
	if err := runPack(packages.KindLanguagePack, []string{"--list-dirs"}, &out); err == nil {
		t.Error("--list-dirs must not be a flag of i18n pack")
	}
}
