package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func i18nRoot(t *testing.T, decls string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range map[string]string{
		"go.mod":        "module hatamoto.dev/core\n\ngo 1.24\n",
		"x/x.go":        "package x\n\nimport \"hatamoto.dev/core/internal/i18n\"\n\n" + decls + "\n",
		i18nCatalogPath: "",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(i18nCatalogPath))); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestI18nExtractWrites(t *testing.T) {
	root := i18nRoot(t, `var _ = i18n.M("core.test.hello", "Hello")`)
	var out, errOut bytes.Buffer
	if err := runI18nExtract([]string{"--root", root}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, filepath.FromSlash(i18nCatalogPath))
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := i18n.MarshalFile(i18n.File{Format: 1, Scope: "public", Locale: "en", Entries: []i18n.Entry{{ID: "core.test.hello", Text: "Hello"}}})
	if !bytes.Equal(got, want) {
		t.Fatalf("file:\n%s\nwant:\n%s", got, want)
	}
	if !strings.Contains(out.String(), "wrote ") || !strings.Contains(out.String(), "(1 strings)") {
		t.Errorf("out = %q", out.String())
	}
	before, _ := os.Stat(path)
	out.Reset()
	if err := runI18nExtract([]string{"--root", root}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(path)
	if !strings.Contains(out.String(), "up to date") || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("second run: %q, mtime %v -> %v", out.String(), before.ModTime(), after.ModTime())
	}
}

func TestI18nExtractCheckDrift(t *testing.T) {
	root := i18nRoot(t, `var _ = i18n.M("core.test.hello", "Hello")`)
	var out, errOut bytes.Buffer
	if err := runI18nExtract([]string{"--root", root}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runI18nExtract([]string{"--root", root, "--check"}, &out, &errOut); err != nil {
		t.Fatalf("equal: %v", err)
	}
	src := filepath.Join(root, "x", "x.go")
	b, _ := os.ReadFile(src)
	if err := os.WriteFile(src, append(b, "var _ = i18n.M(\"core.test.added\", \"Added\")\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, filepath.FromSlash(i18nCatalogPath))
	snapshot, _ := os.ReadFile(path)
	out.Reset()
	err := runI18nExtract([]string{"--root", root, "--check"}, &out, &errOut)
	var ee exitError
	if !errors.As(err, &ee) || ee.code != 2 {
		t.Fatalf("err = %v, want exit 2", err)
	}
	if !strings.Contains(out.String(), "+ core.test.added") {
		t.Errorf("out = %q", out.String())
	}
	if now, _ := os.ReadFile(path); !bytes.Equal(now, snapshot) {
		t.Error("--check wrote the file")
	}
}

func TestI18nExtractStdout(t *testing.T) {
	root := i18nRoot(t, `var _ = i18n.M("core.test.hello", "Hello")`)
	var out, errOut bytes.Buffer
	if err := runI18nExtract([]string{"--root", root, "--out", "-"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	f, err := i18n.ParseFile(out.Bytes())
	if err != nil || len(f.Entries) != 1 {
		t.Fatalf("stdout: %q, %v", out.String(), err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(i18nCatalogPath))); err == nil {
		t.Error("--out - wrote the default file")
	}
}

func TestI18nExtractWrongRoot(t *testing.T) {
	var out, errOut bytes.Buffer
	for _, gomod := range []string{"", "module example.test/other\n"} {
		root := t.TempDir()
		if gomod != "" {
			if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(gomod), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		err := runI18nExtract([]string{"--root", root}, &out, &errOut)
		if err == nil || !strings.Contains(err.Error(), "backend directory") {
			t.Errorf("go.mod %q: err = %v", gomod, err)
		}
	}
}

func TestI18nUsageListed(t *testing.T) {
	for _, want := range []string{"i18n extract", "i18n import", "i18n check", "i18n pack"} {
		if !strings.Contains(usage, want) {
			t.Errorf("usage lacks %q", want)
		}
	}
	if strings.ContainsAny(i18nUsage, "\u2013\u2014") {
		t.Error("i18nUsage has an en or em dash")
	}
}

func TestI18nExtractWritesBothScopes(t *testing.T) {
	root := i18nRoot(t, "var (\n\t_ = i18n.M(\"core.test.hello\", \"Hello\")\n\t_ = i18n.AM(\"admin.test.save\", \"Save & close\")\n)")
	var out, errOut bytes.Buffer
	if err := runI18nExtract([]string{"--root", root}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(i18nAdminPath)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := i18n.ParseScopeFile(b, i18n.ScopeAdmin)
	if err != nil || len(f.Entries) != 1 || f.Entries[0].ID != "admin.test.save" {
		t.Fatalf("admin file: %+v, %v", f, err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(i18nCatalogPath))); err != nil {
		t.Fatalf("public file: %v", err)
	}
	if strings.Count(out.String(), "wrote ") != 2 {
		t.Errorf("out = %q", out.String())
	}
}

func TestI18nExtractCheckAdminDrift(t *testing.T) {
	root := i18nRoot(t, `var _ = i18n.M("core.test.hello", "Hello")`)
	var out, errOut bytes.Buffer
	if err := runI18nExtract([]string{"--root", root}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "x", "x.go")
	b, _ := os.ReadFile(src)
	if err := os.WriteFile(src, append(b, "var _ = i18n.AM(\"admin.test.added\", \"Added\")\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, filepath.FromSlash(i18nAdminPath))
	snapshot, _ := os.ReadFile(path)
	out.Reset()
	err := runI18nExtract([]string{"--root", root, "--check"}, &out, &errOut)
	var ee exitError
	if !errors.As(err, &ee) || ee.code != 2 {
		t.Fatalf("err = %v, want exit 2", err)
	}
	if !strings.Contains(out.String(), "+ admin.test.added") {
		t.Errorf("out = %q", out.String())
	}
	if now, _ := os.ReadFile(path); !bytes.Equal(now, snapshot) {
		t.Error("--check wrote the admin file")
	}
}

func TestI18nExtractScopeAdminStdout(t *testing.T) {
	root := i18nRoot(t, "var (\n\t_ = i18n.M(\"core.test.hello\", \"Hello\")\n\t_ = i18n.AM(\"admin.test.save\", \"Save\")\n)")
	var out, errOut bytes.Buffer
	if err := runI18nExtract([]string{"--root", root, "--scope", "admin", "--out", "-"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	f, err := i18n.ParseScopeFile(out.Bytes(), i18n.ScopeAdmin)
	if err != nil || len(f.Entries) != 1 {
		t.Fatalf("stdout: %+v, %v", f, err)
	}
}

func TestI18nExtractLiterals(t *testing.T) {
	root := i18nRoot(t, `var _ = i18n.M("core.test.hello", "Hello")`)
	page := filepath.Join(root, "web", "admin", "pages", "a.html")
	if err := os.MkdirAll(filepath.Dir(page), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte("<p>Hi</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := runI18nExtract([]string{"--root", root, "--literals"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"     1  web/admin/pages\n", "     1  total\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("out = %q, want %q", out.String(), want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(i18nCatalogPath))); err == nil {
		t.Error("--literals wrote the public file")
	}
	for _, bad := range [][]string{{"--literals", "--check"}, {"--literals", "--out", "-"}} {
		if err := runI18nExtract(append([]string{"--root", root}, bad...), &out, &errOut); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestI18nExtractBadScope(t *testing.T) {
	root := i18nRoot(t, `var _ = i18n.M("core.test.hello", "Hello")`)
	var out, errOut bytes.Buffer
	if err := runI18nExtract([]string{"--root", root, "--scope", "bogus"}, &out, &errOut); err == nil {
		t.Fatal("--scope bogus accepted")
	}
}

func TestI18nExtractPublicIgnoresBrokenAdminTemplate(t *testing.T) {
	root := i18nRoot(t, `var _ = i18n.M("core.test.hello", "Hello")`)
	broken := filepath.Join(root, "web", "admin", "broken.html")
	if err := os.MkdirAll(filepath.Dir(broken), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("{{"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--root", root, "--scope", "public"},
		{"--root", root, "--out", "-"},
		{"--root", root, "--out", filepath.Join(t.TempDir(), "p.json")},
	} {
		var out, errOut bytes.Buffer
		if err := runI18nExtract(args, &out, &errOut); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	var out, errOut bytes.Buffer
	err := runI18nExtract([]string{"--root", root}, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "broken.html") {
		t.Fatalf("plain extract err = %v, want one naming broken.html", err)
	}
}

func TestI18nExtractLiteralsRefusesPublicScope(t *testing.T) {
	root := i18nRoot(t, `var _ = i18n.M("core.test.hello", "Hello")`)
	var out, errOut bytes.Buffer
	err := runI18nExtract([]string{"--root", root, "--literals", "--scope", "public"}, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "--scope public") {
		t.Fatalf("err = %v", err)
	}
}
