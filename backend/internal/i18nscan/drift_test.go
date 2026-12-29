package i18nscan

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

// TestCatalogMatchesSource: the committed English catalog is exactly what the
// declarations in the Go source extract to (generated, then committed).
func TestCatalogMatchesSource(t *testing.T) {
	entries, err := Scan("../..") // backend module root
	if err != nil {
		t.Fatal(err)
	}
	got, err := i18n.MarshalFile(i18n.File{Format: i18n.FileFormat, Scope: i18n.ScopePublic, Locale: "en", Entries: entries})
	if err != nil {
		t.Fatal(err)
	}
	want, err := i18n.MarshalFile(i18n.EnglishFile(i18n.Public()))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		added, removed, changed := Diff(i18n.Public().Entries(), entries)
		t.Fatalf("catalog drift (+%v -%v ~%v); run: cd backend && go run ./cmd/hatamoto i18n extract", added, removed, changed)
	}
}

// TestAdminCatalogMatchesSource: the committed admin catalog is exactly what
// the AM and AP declarations in the Go source extract to.
func TestAdminCatalogMatchesSource(t *testing.T) {
	res, err := ScanAll("../..")
	if err != nil {
		t.Fatal(err)
	}
	got, err := i18n.MarshalFile(i18n.File{Format: i18n.FileFormat, Scope: i18n.ScopeAdmin, Locale: "en", Entries: res.Admin})
	if err != nil {
		t.Fatal(err)
	}
	want, err := i18n.MarshalFile(i18n.File{Format: i18n.FileFormat, Scope: i18n.ScopeAdmin, Locale: "en", Entries: i18n.Admin().Entries()})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		added, removed, changed := Diff(i18n.Admin().Entries(), res.Admin)
		t.Fatalf("admin catalog drift (+%v -%v ~%v); run: cd backend && go run ./cmd/hatamoto i18n extract", added, removed, changed)
	}
}

// TestLiteralCountsDeterministic: two scans of the real tree agree, and the
// counts cover both templates and Go carriers.
func TestLiteralCountsDeterministic(t *testing.T) {
	a, err := ScanLiterals("../..")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ScanLiterals("../..")
	if err != nil {
		t.Fatal(err)
	}
	ca, cb := CountByDir(a), CountByDir(b)
	if !reflect.DeepEqual(ca, cb) {
		t.Fatal("literal counts differ between two runs")
	}
	if ca["web/admin/partials"] == 0 || ca["web/admin/js"] == 0 || ca["internal/admin"] == 0 {
		t.Fatalf("expected literals in web/admin/partials and internal/admin, got %v", ca)
	}
	t.Logf("%d literals in %d directories", len(a), len(ca))
}

func TestScanAllChecksRefs(t *testing.T) {
	root := t.TempDir()
	write(t, root, "web/admin/pages/x.html", `{{tr . "admin.t.a"}}`)
	_, err := ScanAll(root)
	if err == nil || !strings.Contains(err.Error(), "web/admin/pages/x.html:1") {
		t.Fatalf("undeclared ref: %v", err)
	}
	write(t, root, "x/x.go", goFile(std, `var _ = i18n.AM("admin.t.a", "A")`))
	res, err := ScanAll(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Admin) != 1 || len(res.Refs) != 1 || len(res.Public) != 0 {
		t.Fatalf("result = %+v", res)
	}
}

func TestScanAllScripts(t *testing.T) {
	root := t.TempDir()
	write(t, root, "web/admin/js/x.js", `el.textContent = tx(el, "admin.t.a", "Saved it.");`)
	write(t, root, "web/admin/pages/x.html", `<p{{with trScript . "admin.t.a"}} data-hm-t="{{.}}"{{end}}></p>`)
	res, err := ScanAll(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Scripts) != 1 || len(res.Admin) != 1 || res.Admin[0].ID != "admin.t.a" || len(res.Refs) != 1 || !res.Refs[0].Script {
		t.Fatalf("result = %+v", res)
	}
	if len(res.Literals) != 0 {
		t.Fatalf("a tx declaration is not a literal: %+v", res.Literals)
	}
	write(t, root, "web/admin/pages/y.html", `{{with trScript . "admin.t.b"}}{{end}}`)
	if _, err := ScanAll(root); err == nil || !strings.Contains(err.Error(), "web/admin/pages/y.html:1") || !strings.Contains(err.Error(), `tx(el, "admin.t.b", "English")`) {
		t.Fatalf("undeclared script ref: %v", err)
	}
}

func TestScanAllScriptsPlural(t *testing.T) {
	root := t.TempDir()
	write(t, root, "web/admin/js/x.js", `el.textContent = txn(el, "admin.t.n", n, "{n} items", "{n} item");`)
	write(t, root, "web/admin/pages/x.html", `<p{{with trScript . "admin.t.n"}} data-hm-t="{{.}}"{{end}}></p>`)
	res, err := ScanAll(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Admin) != 1 || res.Admin[0].Text != "{n} items" || res.Admin[0].Plural["one"] != "{n} item" || len(res.Literals) != 0 {
		t.Fatalf("result = %+v", res)
	}
}
