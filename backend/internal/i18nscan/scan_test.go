package i18nscan

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func goFile(imp, body string) string {
	return "package x\n\nimport " + imp + "\n\n" + body + "\n"
}

const std = `"hatamoto.dev/core/internal/i18n"`

func TestScanFindsM(t *testing.T) {
	root := t.TempDir()
	write(t, root, "x/x.go", goFile(std, `var _ = i18n.M("core.test.hello", "Hello")`))
	got, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []i18n.Entry{{ID: "core.test.hello", Text: "Hello"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	decls, _ := ScanDir(root)
	if len(decls) != 1 || decls[0].Pos != "x/x.go:5" {
		t.Fatalf("decls %+v", decls)
	}
}

func TestScanFindsP(t *testing.T) {
	root := t.TempDir()
	write(t, root, "x/x.go", goFile(std, `var _ = i18n.P("core.test.items", "{n} items", "one", "{n} item")
var _ = i18n.P("core.test.items", "{n} items", "one", "{n} item")`))
	got, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []i18n.Entry{{ID: "core.test.items", Text: "{n} items", Plural: map[string]string{"one": "{n} item"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestScanFindsAlias(t *testing.T) {
	root := t.TempDir()
	write(t, root, "x/x.go", goFile(`l10n `+std, `var _ = l10n.M("core.test.alias", "Alias")`))
	got, err := Scan(root)
	if err != nil || len(got) != 1 || got[0].ID != "core.test.alias" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestScanIgnoresForeignI18n(t *testing.T) {
	root := t.TempDir()
	write(t, root, "x/x.go", goFile(`"example.test/other/i18n"`, `var _ = i18n.M("admin.x", "X")`))
	write(t, root, "y/y.go", goFile(std+"\nimport other \"example.test/other/i18n\"", `var _ = other.M("admin.y", "Y")
var _ = i18n.M("core.test.ok", "OK")`))
	got, err := Scan(root)
	if err != nil || len(got) != 1 || got[0].ID != "core.test.ok" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestScanSkips(t *testing.T) {
	root := t.TempDir()
	body := goFile(std, `var _ = i18n.M("core.test.skipped", "No")`)
	for _, rel := range []string{"x/x_test.go", "testdata/a.go", "x/testdata/a.go", "vendor/a.go", "node_modules/a.go", ".git/a.go", "x/.hidden/a.go"} {
		write(t, root, rel, body)
	}
	write(t, root, "x/x.go", goFile(std, `var _ = i18n.M("core.test.kept", "Yes")`))
	got, err := Scan(root)
	if err != nil || len(got) != 1 || got[0].ID != "core.test.kept" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestScanRefuses(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"non-literal id":   {"var id = \"core.test.a\"\nvar _ = i18n.M(id, \"A\")", "file.go:6"},
		"non-literal text": {"var _ = i18n.M(\"core.test.a\", \"A\"+\"b\")", "file.go:5"},
		"admin id":         {"var _ = i18n.M(\"admin.x\", \"X\")", "file.go:5"},
		"odd forms":        {"var _ = i18n.P(\"core.test.a\", \"{n} a\", \"one\")", "file.go:5"},
		"markup":           {"var _ = i18n.M(\"core.test.a\", \"<b>\")", "file.go:5"},
		"category":         {"var _ = i18n.P(\"core.test.a\", \"{n} a\", \"many2\", \"{n} b\")", "file.go:5"},
		"two texts":        {"var _ = i18n.M(\"core.test.a\", \"A\")\nvar _ = i18n.M(\"core.test.a\", \"B\")", "file.go:6"},
	} {
		root := t.TempDir()
		write(t, root, "file.go", goFile(std, tc.body))
		_, err := Scan(root)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want containing %q", name, err, tc.want)
		}
	}
	root := t.TempDir()
	write(t, root, "a.go", goFile(std, "var _ = i18n.M(\"core.test.a\", \"A\")"))
	write(t, root, "b.go", goFile(std, "var _ = i18n.M(\"core.test.a\", \"B\")"))
	if _, err := Scan(root); err == nil || !strings.Contains(err.Error(), "a.go:5") || !strings.Contains(err.Error(), "b.go:5") {
		t.Errorf("two texts must name both positions: %v", err)
	}
	write(t, root, "b.go", goFile(`. `+std, "var _ = M(\"core.test.a\", \"A\")"))
	if _, err := Scan(root); err == nil || !strings.Contains(err.Error(), "dot/blank") {
		t.Errorf("dot import: %v", err)
	}
}

func TestDiffReportsAddedDeclaration(t *testing.T) {
	root := t.TempDir()
	write(t, root, "x/x.go", goFile(std, `var _ = i18n.M("core.test.a", "A")`))
	before, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "x/x.go", goFile(std, `var _ = i18n.M("core.test.a", "A")
var _ = i18n.M("core.test.b", "B")`))
	after, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	added, removed, changed := Diff(before, after)
	if !reflect.DeepEqual(added, []string{"core.test.b"}) || removed != nil || changed != nil {
		t.Fatalf("added %v removed %v changed %v", added, removed, changed)
	}
	added, removed, changed = Diff(after, []i18n.Entry{{ID: "core.test.a", Text: "A2"}})
	if added != nil || !reflect.DeepEqual(removed, []string{"core.test.b"}) || !reflect.DeepEqual(changed, []string{"core.test.a"}) {
		t.Fatalf("added %v removed %v changed %v", added, removed, changed)
	}
}

func TestScanDeterministic(t *testing.T) {
	root := t.TempDir()
	for _, n := range []string{"c", "a", "b"} {
		write(t, root, n+"/x.go", goFile(std, `var _ = i18n.M("core.test.`+n+`", "`+n+`")`))
	}
	first, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		again, _ := Scan(root)
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("differs: %+v vs %+v", first, again)
		}
	}
	if first[0].ID != "core.test.a" || first[2].ID != "core.test.c" {
		t.Fatalf("not sorted: %+v", first)
	}
}
