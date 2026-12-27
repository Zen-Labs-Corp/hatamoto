package i18nscan

import (
	"bytes"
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
