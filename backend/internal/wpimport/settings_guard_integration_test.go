//go:build integration

package wpimport

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/siteconfig"
)

// guardRig is a site and two pages for the settings guard tests: what the
// site row held before (restored at the end), the WordPress front page and a
// page the owner may choose as the home page instead.
type guardRig struct {
	t            *testing.T
	d            *Deps
	front, other uuid.UUID
}

func newGuardRig(t *testing.T, hosts ...string) *guardRig {
	t.Helper()
	ctx := context.Background()
	d, _ := newSEODeps(t)
	pool := d.DB.Pool()
	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('Guard Test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	var name, tagline, tz, lang string
	var extra []byte
	var home *uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT company_name, coalesce(tagline, ''), coalesce(timezone, ''), language, theme_extra, homepage_entity_id FROM hatamoto_site_config`).
		Scan(&name, &tagline, &tz, &lang, &extra, &home); err != nil {
		t.Fatal(err)
	}
	g := &guardRig{t: t, d: d}
	for _, p := range []struct {
		id   *uuid.UUID
		slug string
	}{{&g.front, "guard-front"}, {&g.other, "guard-other"}} {
		if err := pool.QueryRow(ctx, `
			INSERT INTO hatamoto_entities (schema_id, name, slug, status, attributes, published_at)
			SELECT s.id, $1, $1, 'published', '{"content":"<p>Page.</p>"}'::jsonb, now()
			FROM hatamoto_entity_schemas s WHERE s.slug = 'page' RETURNING id`, p.slug).Scan(p.id); err != nil {
			t.Fatal(err)
		}
	}
	cleanup := func() {
		_, _ = pool.Exec(ctx, `UPDATE hatamoto_site_config SET company_name = $1, tagline = $2, timezone = $3, language = $4, theme_extra = $5, homepage_entity_id = $6`,
			name, tagline, tz, lang, extra, home)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE id IN ($1, $2)`, g.front, g.other)
		for _, h := range hosts {
			ref := NewStore(pool, "https://"+h).Ref()
			_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, ref)
			_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_runs WHERE source_ref = $1`, ref)
		}
		d.Site.Invalidate()
	}
	t.Cleanup(cleanup)
	return g
}

// wp is what the old site holds in one run of the tests.
type wp struct {
	tagline, timezone, css, sep string
}

func sepField(v string) seoField {
	return seoField{Key: "separator", Label: "Separator", Path: "separator",
		Apply: func(s *seo.Settings) { s.Separator = v }, Show: func(s seo.Settings) string { return s.Separator }}
}

// start opens a run of host (or resumes one) the way Runner.Run does, up to
// the point where the steps begin.
func (g *guardRig) start(host string, w wp, resume uuid.UUID) *Runner {
	g.t.Helper()
	ctx := context.Background()
	st := NewStore(g.d.DB.Pool(), "https://"+host)
	dump := &Dump{Site: Site{URL: "https://" + host, Title: "Guard Test", Tagline: w.tagline, Timezone: w.timezone, Language: "en_AU",
		Permalink: "/%postname%/", ShowOnFront: "page", FrontPageID: 7}, CustomCSS: w.css}
	r, err := NewRunner(g.d, st, dump, Options{AllowPrivate: true})
	if err != nil {
		g.t.Fatal(err)
	}
	if resume != uuid.Nil {
		if r.run, err = st.GetRun(ctx, resume); err == nil {
			err = st.ResumeRun(ctx, resume)
		}
	} else {
		r.run, err = st.StartRun(ctx, RunRunning, nil)
	}
	if err != nil {
		g.t.Fatal(err)
	}
	r.res.RunID, r.res.Report = r.run.ID, &Report{}
	r.state = &SiteState{Mode: ModeEmpty}
	if err := r.loadSettingPrints(ctx); err != nil {
		g.t.Fatal(err)
	}
	return r
}

// steps runs the steps that write site settings: site settings and
// Additional CSS, the trailing slash, the SEO settings and the home page.
func (g *guardRig) steps(r *Runner, w wp) {
	g.t.Helper()
	ctx := context.Background()
	if err := r.importSettings(ctx); err != nil {
		g.t.Fatal(err)
	}
	r.applyTrailingSlash(ctx)
	r.applySEOPlan(ctx, &SEOResult{}, seoPlan{Fields: []seoField{sepField(w.sep)}})
	front, err := g.d.Entities.GetEntity(ctx, g.front)
	if err != nil {
		g.t.Fatal(err)
	}
	r.infos["7"] = &entInfo{item: &Item{ID: "7", Title: front.Name}, ent: front}
	if err := r.finish(ctx); err != nil {
		g.t.Fatal(err)
	}
}

func (g *guardRig) finish(r *Runner, status string) {
	g.t.Helper()
	if err := r.st.FinishRun(context.Background(), r.run.ID, status, r.res, nil); err != nil {
		g.t.Fatal(err)
	}
}

// state reads the settings the steps write.
func (g *guardRig) state() (cfg *siteconfig.Config, sep string) {
	g.t.Helper()
	ctx := context.Background()
	g.d.Site.Invalidate()
	cfg, err := g.d.Site.Get(ctx)
	if err != nil {
		g.t.Fatal(err)
	}
	g.d.SEO.Invalidate()
	s, err := g.d.SEO.Get(ctx)
	if err != nil {
		g.t.Fatal(err)
	}
	return cfg, s.Separator
}

func keptNames(r *Runner) []string {
	var out []string
	for _, k := range r.res.KeptSettings {
		out = append(out, k.Name)
	}
	return out
}

// A re-sync refreshes the site settings the import wrote and nobody changed
// since, and leaves the ones the owner changed here alone, listing them by
// their admin names. It put the WordPress tagline back over the owner's, with
// no line in the report.
func TestResyncKeepsSettingsChangedHere_Integration(t *testing.T) {
	const host = "guard-resync.example.test"
	g := newGuardRig(t, host)
	ctx := context.Background()

	first := wp{tagline: "Gutters fixed right", timezone: "Australia/Melbourne", css: "a{color:red}", sep: "-"}
	r := g.start(host, first, uuid.Nil)
	g.steps(r, first)
	g.finish(r, RunCompleted)
	cfg, sep := g.state()
	if cfg.Tagline != first.tagline || cfg.Timezone != first.timezone || !cfg.TrailingSlash() || render.AdditionalCSS(cfg.ThemeExtra) != first.css ||
		sep != "-" || cfg.HomepageEntityID != g.front {
		t.Fatalf("first import: tagline %q, time zone %q, slash %v, css %q, separator %q, home %s",
			cfg.Tagline, cfg.Timezone, cfg.TrailingSlash(), render.AdditionalCSS(cfg.ThemeExtra), sep, cfg.HomepageEntityID)
	}
	if len(r.res.KeptSettings) > 0 {
		t.Fatalf("first import kept %v", keptNames(r))
	}

	// The owner changes five settings here; WordPress changes its tagline,
	// time zone, CSS and separator.
	owner := "Gutter care for the eastern suburbs"
	if _, err := g.d.Site.Update(ctx, siteconfig.UpdateInput{Tagline: &owner, HomepageEntityID: &g.other}); err != nil {
		t.Fatal(err)
	}
	if err := g.d.Site.SetTrailingSlash(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := g.d.Site.PatchThemeExtra(ctx, render.AdditionalCSSKey, customCSSValue("b{color:blue}")); err != nil {
		t.Fatal(err)
	}
	if err := g.d.SEO.Merge(ctx, func(s *seo.Settings) { s.Separator = "•" }); err != nil {
		t.Fatal(err)
	}
	second := wp{tagline: "Gutter repairs across the east", timezone: "Australia/Sydney", css: "a{color:green}", sep: "»"}
	r = g.start(host, second, uuid.Nil)
	g.steps(r, second)
	g.finish(r, RunCompleted)
	cfg, sep = g.state()
	if cfg.Tagline != owner {
		t.Errorf("tagline %q, want the owner's %q kept", cfg.Tagline, owner)
	}
	if cfg.Timezone != second.timezone {
		t.Errorf("time zone %q, want the new WordPress %q: nobody changed it here", cfg.Timezone, second.timezone)
	}
	if cfg.TrailingSlash() {
		t.Error("trailing slash turned back on after the owner turned it off")
	}
	if got := render.AdditionalCSS(cfg.ThemeExtra); got != "b{color:blue}" {
		t.Errorf("Additional CSS %q, want the owner's kept", got)
	}
	if sep != "•" {
		t.Errorf("separator %q, want the owner's kept", sep)
	}
	if cfg.HomepageEntityID != g.other {
		t.Errorf("home page %s, want the owner's choice %s kept", cfg.HomepageEntityID, g.other)
	}
	want := []string{"Tagline (Settings > General)", "Additional CSS (Theme > Additional CSS)", "Trailing slash (Settings > General > URLs)",
		"Separator (Settings > SEO)", "Homepage (Settings > General)"}
	if got := keptNames(r); !slices.Equal(got, want) {
		t.Errorf("kept settings %q, want %q", got, want)
	}
	for _, k := range r.res.KeptSettings {
		if k.Name == "Homepage (Settings > General)" && (k.Here != "guard-other" || k.WordPress != "guard-front") {
			t.Errorf("home page row %+v, want the page titles", k)
		}
		if k.Name == "Tagline (Settings > General)" && (k.Here != owner || k.WordPress != second.tagline) {
			t.Errorf("tagline row %+v", k)
		}
	}
	if !slices.ContainsFunc(r.res.Warnings, func(w string) bool { return strings.Contains(w, "5 site settings were changed here") }) {
		t.Errorf("no warning names the settings kept: %q", r.res.Warnings)
	}

	// A third run changes nothing the owner set, and still refreshes the rest.
	third := wp{tagline: second.tagline, timezone: "Australia/Perth", css: second.css, sep: second.sep}
	r = g.start(host, third, uuid.Nil)
	g.steps(r, third)
	g.finish(r, RunCompleted)
	if cfg, _ = g.state(); cfg.Tagline != owner || cfg.Timezone != third.timezone {
		t.Errorf("third run: tagline %q, time zone %q", cfg.Tagline, cfg.Timezone)
	}
}

// Resuming an interrupted first import applies every setting, whether the run
// stopped before or after the settings step: a first import sets the site up
// like the WordPress site, and a resume finishes that run.
func TestResumedFirstImportAppliesSettings_Integration(t *testing.T) {
	const early, late = "guard-resume-early.example.test", "guard-resume-late.example.test"
	g := newGuardRig(t, early, late)
	ctx := context.Background()
	w := wp{tagline: "Gutters fixed right", timezone: "Australia/Melbourne", css: "a{color:red}", sep: "-"}

	for _, tc := range []struct {
		host        string
		beforeSteps bool // interrupted before any setting was written
	}{{early, true}, {late, false}} {
		t.Run(tc.host, func(t *testing.T) {
			// The setup wizard's values, unlike WordPress's.
			setup, tz := "Just another site", "UTC"
			if _, err := g.d.Site.Update(ctx, siteconfig.UpdateInput{Tagline: &setup, Timezone: &tz}); err != nil {
				t.Fatal(err)
			}
			if err := g.d.Site.SetTrailingSlash(ctx, false); err != nil {
				t.Fatal(err)
			}
			r := g.start(tc.host, w, uuid.Nil)
			if !tc.beforeSteps {
				g.steps(r, w)
			}
			g.finish(r, RunFailed)
			id := r.run.ID

			r = g.start(tc.host, w, id)
			if r.run.ID != id {
				t.Fatalf("resumed run %s, want %s", r.run.ID, id)
			}
			g.steps(r, w)
			g.finish(r, RunCompleted)
			cfg, sep := g.state()
			if cfg.Tagline != w.tagline || cfg.Timezone != w.timezone || !cfg.TrailingSlash() || render.AdditionalCSS(cfg.ThemeExtra) != w.css ||
				sep != "-" || cfg.HomepageEntityID != g.front {
				t.Errorf("after the resume: tagline %q, time zone %q, slash %v, css %q, separator %q, home %s",
					cfg.Tagline, cfg.Timezone, cfg.TrailingSlash(), render.AdditionalCSS(cfg.ThemeExtra), sep, cfg.HomepageEntityID)
			}
			if len(r.res.KeptSettings) > 0 {
				t.Errorf("the resumed first import kept %v", keptNames(r))
			}
		})
	}
}

// A site imported before these records existed has none: a re-sync then
// keeps a setting that differs from WordPress (it may be the owner's) and
// lists it, and records one that matches, so the next re-sync refreshes it.
func TestResyncWithoutRecordsKeepsDifferingSettings_Integration(t *testing.T) {
	const host = "guard-upgrade.example.test"
	g := newGuardRig(t, host)
	ctx := context.Background()
	w := wp{tagline: "Gutters fixed right", timezone: "Australia/Melbourne", css: "a{color:red}", sep: "-"}
	r := g.start(host, w, uuid.Nil)
	g.finish(r, RunCompleted) // an earlier import that recorded nothing

	mine, tz := "Gutter care for the eastern suburbs", w.timezone
	if _, err := g.d.Site.Update(ctx, siteconfig.UpdateInput{Tagline: &mine, Timezone: &tz}); err != nil {
		t.Fatal(err)
	}
	r = g.start(host, w, uuid.Nil)
	g.steps(r, w)
	g.finish(r, RunCompleted)
	cfg, _ := g.state()
	if cfg.Tagline != mine {
		t.Errorf("tagline %q, want %q kept", cfg.Tagline, mine)
	}
	if !slices.Contains(keptNames(r), "Tagline (Settings > General)") || slices.Contains(keptNames(r), "Time zone (Settings > General)") {
		t.Errorf("kept %q, want the tagline listed and not the time zone", keptNames(r))
	}

	w.timezone = "Australia/Sydney"
	r = g.start(host, w, uuid.Nil)
	g.steps(r, w)
	if cfg, _ = g.state(); cfg.Timezone != w.timezone {
		t.Errorf("time zone %q, want the WordPress change: the last run recorded the value it matched", cfg.Timezone)
	}
}
