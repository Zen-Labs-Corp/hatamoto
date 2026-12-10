package wpimport

import (
	"strings"
	"testing"
)

func TestPermalinkTrailingSlash(t *testing.T) {
	for in, want := range map[string]bool{
		"/%postname%/": true, "/%year%/%postname%": false, "": false, "/": false,
	} {
		if got := PermalinkTrailingSlash(in); got != want {
			t.Errorf("PermalinkTrailingSlash(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestScanTrailingSlash(t *testing.T) {
	d := &Dump{Site: Site{Permalink: "/%postname%/"}}
	r := Scan(d, "test")
	if !r.TrailingSlash {
		t.Fatal("TrailingSlash not set for a slash structure")
	}
	if !strings.Contains(r.Summary(), "Trailing slash: on (WordPress permalinks end in /)") {
		t.Errorf("summary lacks the trailing slash line:\n%s", r.Summary())
	}
	d.Site.Permalink = "/%postname%"
	r = Scan(d, "test")
	if r.TrailingSlash || strings.Contains(r.Summary(), "Trailing slash") {
		t.Error("slashless structure reported a trailing slash")
	}
}

func TestTrailingSlashDecision(t *testing.T) {
	cases := []struct {
		name   string
		mode   SiteMode
		noPerm bool
		pm     string
		on     bool
		line   string
	}{
		{"no permalinks", ModeEmpty, true, "/%postname%/", false, ""},
		{"existing site", ModeExisting, false, "/%postname%/", false, trailingSlashExistingLine},
		{"empty site", ModeEmpty, false, "/%postname%/", true, trailingSlashOnLine},
		{"no slash", ModeEmpty, false, "/%postname%", false, ""},
	}
	for _, c := range cases {
		on, line := trailingSlashDecision(c.mode, c.noPerm, c.pm)
		if on != c.on || line != c.line {
			t.Errorf("%s: got (%v, %q), want (%v, %q)", c.name, on, line, c.on, c.line)
		}
	}
}
