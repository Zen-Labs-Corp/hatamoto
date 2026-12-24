//go:build integration

package wpimport

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/render"
)

// The palette rules go behind the custom CSS, a second import replaces them
// without doubling anything, and rules the owner changed are kept.
func TestImportKeepsPaletteColours_Integration(t *testing.T) {
	ctx := context.Background()
	d, _ := newSEODeps(t)
	reset := func() {
		_, _ = d.DB.Pool().Exec(ctx, `UPDATE hatamoto_site_config SET theme_extra = theme_extra - 'additional_css'`)
		d.Site.Invalidate()
	}
	reset()
	t.Cleanup(reset)
	run := func(mode SiteMode, css, tea string) *Runner {
		t.Helper()
		r := customCSSRunner(t, d, mode, css)
		r.dump.Items = []Item{{ID: "1", Type: "page", Status: "publish", Title: "Tea", Content: `<p class="has-tea-background-color has-background">x</p>`}}
		r.dump.Palette, r.dump.PaletteRead = &Palette{Colors: map[string]string{"tea": tea}}, true
		if err := r.importSettings(ctx); err != nil {
			t.Fatal(err)
		}
		return r
	}

	r := run(ModeEmpty, "a{color:red}", "#c0ffee")
	first := storedCSS(t, d)
	if !strings.HasPrefix(first, "a{color:red}\n") || !strings.Contains(first, ".has-tea-background-color { background-color: #c0ffee !important; }") {
		t.Fatalf("stored %q", first)
	}
	if !strings.HasPrefix(r.res.Report.ThemeColours, "1 colour kept") {
		t.Errorf("report line %q", r.res.Report.ThemeColours)
	}
	run(ModeEmpty, "a{color:red}", "#c0ffee")
	if got := storedCSS(t, d); got != first {
		t.Errorf("a second import changed the CSS\n got %q\nwant %q", got, first)
	}
	run(ModeEmpty, "a{color:red}", "#aabbcc")
	if got := storedCSS(t, d); strings.Contains(got, "#c0ffee") || !strings.Contains(got, "#aabbcc") || strings.Count(got, "a{color:red}") != 1 {
		t.Errorf("a new value was not taken: %q", got)
	}

	// The owner changes a rule: it stays.
	edited := strings.Replace(storedCSS(t, d), "#aabbcc", "#010203", 1)
	if err := d.Site.PatchThemeExtra(ctx, render.AdditionalCSSKey, customCSSValue(edited)); err != nil {
		t.Fatal(err)
	}
	r = run(ModeEmpty, "a{color:red}", "#c0ffee")
	if got := storedCSS(t, d); !strings.Contains(got, "#010203") || strings.Contains(got, "#c0ffee") || strings.Count(got, paletteStart) != 1 {
		t.Errorf("the owner's rule was not kept: %q", got)
	}
	if !strings.Contains(r.res.Report.ThemeColours, "were kept") {
		t.Errorf("report line %q", r.res.Report.ThemeColours)
	}

	// A site with content of its own keeps its CSS, and the report says so.
	reset()
	r = run(ModeExisting, "", "#c0ffee")
	if got := storedCSS(t, d); got != "" {
		t.Errorf("CSS of a site with content was changed: %q", got)
	}
	if !strings.Contains(strings.Join(r.res.Warnings, "\n"), "colours of the old WordPress theme") {
		t.Errorf("warnings %v", r.res.Warnings)
	}
}
