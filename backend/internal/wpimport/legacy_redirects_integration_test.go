//go:build integration

package wpimport

import (
	"context"
	"slices"
	"testing"
)

// The first import into an empty site turns legacy_wp_redirects on, so old
// feeds, page numbers and date archives keep working without an API call. A
// re-sync leaves the owner's choice alone, and a site with content of its own
// keeps its setting and is told where the switch is.
func TestImportSettingsTurnsOnWordPressRedirects(t *testing.T) {
	ctx := context.Background()
	d, _ := newSEODeps(t)
	set := func(on bool) {
		if _, err := d.DB.Pool().Exec(ctx, `UPDATE hatamoto_site_config SET legacy_wp_redirects = $1`, on); err != nil {
			t.Fatal(err)
		}
		d.Site.Invalidate()
	}
	stored := func() bool {
		d.Site.Invalidate()
		cfg, err := d.Site.Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return cfg.LegacyWPRedirects
	}
	set(false)
	t.Cleanup(func() { set(false) })
	run := func(mode SiteMode, runNumber int) *Runner {
		r, err := NewRunner(d, nil, &Dump{Site: Site{URL: "https://old.example", Title: "Old"}}, Options{AllowPrivate: true})
		if err != nil {
			t.Fatal(err)
		}
		r.state = &SiteState{Mode: mode}
		r.res.Report = &Report{}
		r.res.RunNumber = runNumber
		if err := r.importSettings(ctx); err != nil {
			t.Fatal(err)
		}
		return r
	}

	r := run(ModeEmpty, 1)
	if !stored() {
		t.Fatal("the first import into an empty site left legacy_wp_redirects off")
	}
	if !slices.Contains(r.res.Warnings, legacyWPOnLine) {
		t.Errorf("the report does not say it was turned on: %q", r.res.Warnings)
	}

	set(false) // the owner turned it off after the first import
	r = run(ModeEmpty, 2)
	if stored() {
		t.Error("a re-sync turned the setting back on")
	}
	if slices.Contains(r.res.Warnings, legacyWPOnLine) {
		t.Errorf("a re-sync says it turned the setting on: %q", r.res.Warnings)
	}

	r = run(ModeExisting, 1)
	if stored() {
		t.Error("an import into a site with content changed the setting")
	}
	if !slices.Contains(r.res.Warnings, legacyWPExistingLine) {
		t.Errorf("a site with content is not told where the switch is: %q", r.res.Warnings)
	}
}
