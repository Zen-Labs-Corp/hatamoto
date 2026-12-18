package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The wizard takes an SEO plugin settings file; the CLI takes the same file
// with --seo-file and hands it to the runner, never to the stored options.
func TestParseWPFlagsSEOFile(t *testing.T) {
	f, err := parseWPFlags([]string{"--url", "https://old.example", "--seo-file", "rank-math.json"})
	if err != nil {
		t.Fatal(err)
	}
	if f.seoFile != "rank-math.json" {
		t.Fatalf("seoFile = %q", f.seoFile)
	}
	for k, v := range storedOptions(f) {
		if strings.Contains(k, "seo_file") || v == "rank-math.json" {
			t.Errorf("the settings file leaked into stored options: %s=%v", k, v)
		}
	}
}

func TestReadSEOFile(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "rank-math-settings.json")
	if err := os.WriteFile(good, []byte(`{"modules":[],"general":{"google_verify":"abc123"},"titles":{"title_separator":"|"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sf, err := readSEOFile(good)
	if err != nil {
		t.Fatal(err)
	}
	if sf.Plugin != "rankmath" || sf.Values["google_verify"] != "abc123" {
		t.Fatalf("parsed = %+v", sf)
	}

	f := &wpFlags{seoFile: good, seo: sf}
	if got := runnerOptions(f, nil, func(string, string) {}); got.SEOFile != sf {
		t.Errorf("runner options SEOFile = %v, want the parsed file", got.SEOFile)
	}

	if _, err := readSEOFile(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("missing file accepted")
	}
	other := filepath.Join(dir, "other.json")
	if err := os.WriteFile(other, []byte(`{"hello":"world"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSEOFile(other); err == nil || !strings.Contains(err.Error(), "other.json") {
		t.Errorf("unsupported file: err = %v", err)
	}
	big := filepath.Join(dir, "big.json")
	if err := os.WriteFile(big, []byte("{"+strings.Repeat(" ", 2<<20)+"}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSEOFile(big); err == nil {
		t.Error("oversized file accepted")
	}
}
