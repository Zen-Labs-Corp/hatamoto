package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseWPFlagsRedirects(t *testing.T) {
	f, err := parseWPFlags([]string{"--wxr", "x.xml", "--redirects-file", "r.json", "--no-probe-redirects"})
	if err != nil {
		t.Fatal(err)
	}
	if f.redirectsFile != "r.json" || !f.noProbe {
		t.Fatalf("flags = %+v", f)
	}
	o := storedOptions(f)
	if o["no_probe_redirects"] != true {
		t.Errorf("stored options = %v", o)
	}
	for k, v := range o {
		if strings.Contains(k, "redirects_file") || v == "r.json" {
			t.Errorf("the redirects file leaked into stored options: %s=%v", k, v)
		}
	}
}

func TestReadRedirectsFileErrors(t *testing.T) {
	if _, err := readRedirectsFile(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Error("missing file accepted")
	}
	big := filepath.Join(t.TempDir(), "big.json")
	if err := os.WriteFile(big, []byte(strings.Repeat("x", 2<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readRedirectsFile(big); err == nil {
		t.Error("oversized file accepted")
	}
}
