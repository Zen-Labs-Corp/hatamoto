//go:build integration

package wpimport

import (
	"context"
	"strings"
	"testing"
)

// The organization name replaces the site name that page titles end with.
// The report row must say so, and name the WordPress title it replaced.
func TestSEOImportSiteNameRowSaysItReplacedTheTitle_Integration(t *testing.T) {
	d, _ := newSEODeps(t)
	ctx := context.Background()
	f := &SEOFile{Plugin: "rankmath", Values: map[string]any{"knowledgegraph_name": "Example Garden Care Pty Ltd"}}
	r := seoRunner(t, d, "http://127.0.0.1:1", ModeEmpty, Options{NoSEOLive: true, SEOFile: f})
	r.dump.Site.Title = "Example Garden Care"
	if err := r.importSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.importSEO(ctx); err != nil {
		t.Fatal(err)
	}
	var row *SEORow
	for i := range r.res.SEO.Applied {
		if r.res.SEO.Applied[i].Key == "kg.name" {
			row = &r.res.SEO.Applied[i]
		}
	}
	if row == nil {
		t.Fatalf("no kg.name row: %+v", r.res.SEO)
	}
	if !strings.HasPrefix(row.Label, "Site name") {
		t.Errorf("label %q does not say it is the site name", row.Label)
	}
	for _, want := range []string{"Example Garden Care Pty Ltd", `was "Example Garden Care"`, "page titles"} {
		if !strings.Contains(row.Value, want) {
			t.Errorf("value %q lacks %q", row.Value, want)
		}
	}
}
