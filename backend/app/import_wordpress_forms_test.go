package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The wizard takes form export files and "Also import past entries"; the
// command takes the same.
func TestParseWPFlagsForms(t *testing.T) {
	f, err := parseWPFlags([]string{"--url", "https://old.example.test", "--form-file", "wpforms.json", "--form-file", "quote.nff", "--form-entries"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.formFiles, []string{"wpforms.json", "quote.nff"}) || !f.formEntries || f.noForms {
		t.Fatalf("flags = %+v", f)
	}
	o := storedOptions(f)
	if o["form_entries"] != true {
		t.Errorf("stored options = %v", o)
	}
	for k, v := range o {
		if strings.Contains(k, "form_file") || v == "quote.nff" {
			t.Errorf("a form file leaked into stored options: %s=%v", k, v)
		}
	}
	if _, err := parseWPFlags([]string{"--wxr", "x.xml", "--no-forms", "--form-entries"}); err == nil {
		t.Error("--no-forms with --form-entries accepted")
	}
	many := []string{"--wxr", "x.xml"}
	for range 9 {
		many = append(many, "--form-file", "f.json")
	}
	if _, err := parseWPFlags(many); err == nil || !strings.Contains(err.Error(), "at most 8") {
		t.Errorf("nine form files: err = %v", err)
	}
}

// A file that is not a form export stops the command before anything is written.
func TestCheckFormFile(t *testing.T) {
	if err := checkFormFile(filepath.Join("..", "internal", "wpimport", "testdata", "forms", "wpforms-export.json")); err != nil {
		t.Errorf("WPForms export refused: %v", err)
	}
	bad := filepath.Join(t.TempDir(), "notes.json")
	if err := os.WriteFile(bad, []byte(`{"hello":"world"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkFormFile(bad); err == nil || !strings.Contains(err.Error(), "notes.json") {
		t.Errorf("not a form export: err = %v", err)
	}
	if err := checkFormFile(filepath.Join(t.TempDir(), "missing.nff")); err == nil {
		t.Error("missing file accepted")
	}
}

func TestImportSelectionWooPages(t *testing.T) {
	f, err := parseWPFlags([]string{"--wxr", "x.xml"})
	if err != nil {
		t.Fatal(err)
	}
	if importSelection(f).WooPages {
		t.Error("WooCommerce pages selected without --woo-pages")
	}
	if f, err = parseWPFlags([]string{"--wxr", "x.xml", "--woo-pages"}); err != nil {
		t.Fatal(err)
	}
	if !importSelection(f).WooPages {
		t.Error("--woo-pages did not select the WooCommerce pages")
	}
}
