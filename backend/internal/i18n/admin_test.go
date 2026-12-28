package i18n

import (
	"bytes"
	"strings"
	"testing"
)

func TestAdminCatalogEmbedded(t *testing.T) {
	want, err := MarshalFile(File{Format: FileFormat, Scope: ScopeAdmin, Locale: "en", Entries: Admin().Entries()})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(adminJSON, want) {
		t.Fatalf("admin.en.json is not canonical:\n%s\nwant:\n%s", adminJSON, want)
	}
	if Admin().Len() == 0 {
		t.Fatal("shipped admin catalog is empty")
	}
	e, ok := Admin().Lookup("admin.language.title")
	if !ok || e.Text != "Admin language" {
		t.Fatalf("admin.language.title = %+v, %v", e, ok)
	}
}

func TestNewAdminCatalogText(t *testing.T) {
	e := Entry{ID: "admin.t.a", Text: "A & B"}
	if _, err := NewAdminCatalog(e); err != nil {
		t.Fatalf("admin catalog refuses &: %v", err)
	}
	if _, err := NewCatalog(e); err == nil {
		t.Fatal("public catalog accepts &")
	}
	if _, err := NewAdminCatalog(Entry{ID: "admin.t.b", Text: "a <b>"}); err == nil {
		t.Fatal("admin catalog accepts <")
	}
	_, err := NewAdminCatalog(Entry{ID: "admin.t.c", Text: "x", Plural: map[string]string{"lots": "y"}})
	if err == nil || !strings.Contains(err.Error(), "plural category") {
		t.Fatalf("bad plural category: %v", err)
	}
}

func TestParseScopeFile(t *testing.T) {
	adm := `{"format":1,"scope":"admin","locale":"en","entries":[{"id":"admin.t.a","text":"A"}]}`
	pub := `{"format":1,"scope":"public","locale":"en","entries":[]}`
	if f, err := ParseScopeFile([]byte(adm), ScopeAdmin); err != nil || len(f.Entries) != 1 {
		t.Fatalf("admin file: %+v, %v", f, err)
	}
	if _, err := ParseScopeFile([]byte(pub), ScopeAdmin); err == nil {
		t.Fatal("public file read as admin")
	}
	if _, err := ParseScopeFile([]byte(pub), "theme"); err == nil {
		t.Fatal("unknown scope accepted")
	}
	_, err := ParseFile([]byte(adm))
	if err == nil || err.Error() != `catalog scope "admin", this core reads "public"` {
		t.Fatalf("ParseFile of an admin file: %v", err)
	}
}

func TestAdminDeclarationsReturnID(t *testing.T) {
	if got := AM("admin.t.a", "A"); got != "admin.t.a" {
		t.Fatalf("AM = %q", got)
	}
	if got := AP("admin.t.n", "{n} items", "one", "{n} item"); got != "admin.t.n" {
		t.Fatalf("AP = %q", got)
	}
}
