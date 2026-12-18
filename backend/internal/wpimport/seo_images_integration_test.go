//go:build integration

package wpimport

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/siteconfig"
)

// seoImagesRunner is a runner whose settings file names a logo and a default
// share image in the old site's media library, and whose library already
// holds both files (as after the media step's download).
func seoImagesRunner(t *testing.T, d *Deps, mode SiteMode, opts Options) *Runner {
	t.Helper()
	ctx := context.Background()
	if _, err := d.DB.Pool().Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wpseo test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	empty := ""
	if _, err := d.Site.Update(ctx, siteconfig.UpdateInput{LogoURL: &empty}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Site.Update(context.Background(), siteconfig.UpdateInput{LogoURL: &empty}) })
	opts.NoSEOLive = true
	opts.SEOFile = &SEOFile{Plugin: "rankmath", Values: map[string]any{
		"knowledgegraph_logo": "http://127.0.0.1:1/wp-content/uploads/2026/12/logo-square.png",
		"open_graph_image":    "http://127.0.0.1:1/wp-content/uploads/2026/12/og-default-1200x630.jpg",
	}}
	r := seoRunner(t, d, "http://127.0.0.1:1", mode, opts)
	logo, og := "/media/a1/logo.png", "/media/b2/og.jpg"
	r.media.addKey("2026/12/logo-square.png", &media.Media{PublicURL: &logo})
	r.media.addKey("2026/12/og-default.jpg", &media.Media{PublicURL: &og})
	return r
}

func seoRowValues(rows []SEORow) map[string]string {
	out := map[string]string{}
	for _, row := range rows {
		out[row.Key] = row.Value
	}
	return out
}

// The logo and the default share image are files of the old site: the SEO
// step runs before the media step, so they are set from the imported copies
// once the media step has run, instead of being listed as "upload it".
func TestSEOImagesFromImportedMedia_Integration(t *testing.T) {
	d, _ := newSEODeps(t)
	ctx := context.Background()
	r := seoImagesRunner(t, d, ModeEmpty, Options{})
	if err := r.importSEO(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.mediaStep(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := d.SEO.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Social.Image != "/media/b2/og.jpg" {
		t.Errorf("default share image = %q, want the imported file", got.Social.Image)
	}
	cfg, err := d.Site.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LogoURL != "/media/a1/logo.png" {
		t.Errorf("logo = %q, want the imported file", cfg.LogoURL)
	}
	res := r.res.SEO
	if res == nil {
		t.Fatal("no SEO result")
	}
	applied := seoRowValues(res.Applied)
	if applied["social.image"] != "/media/b2/og.jpg" || applied["kg.logo"] != "/media/a1/logo.png" {
		t.Errorf("applied = %+v", res.Applied)
	}
	for _, n := range res.NotMapped {
		if strings.Contains(n, "upload it") {
			t.Errorf("listed as not mapped although imported: %q", n)
		}
	}
}

// A logo the site already has is kept; the share image still comes across.
func TestSEOImagesKeepTheSiteLogo_Integration(t *testing.T) {
	d, _ := newSEODeps(t)
	ctx := context.Background()
	r := seoImagesRunner(t, d, ModeEmpty, Options{})
	mine := "/media/mine/logo.svg"
	if _, err := d.Site.Update(ctx, siteconfig.UpdateInput{LogoURL: &mine}); err != nil {
		t.Fatal(err)
	}
	if err := r.importSEO(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.mediaStep(ctx); err != nil {
		t.Fatal(err)
	}
	cfg, err := d.Site.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LogoURL != mine {
		t.Errorf("logo = %q, want the site's own %q", cfg.LogoURL, mine)
	}
	if v, ok := seoRowValues(r.res.SEO.Applied)["kg.logo"]; ok {
		t.Errorf("kg.logo applied (%q) over the site's logo", v)
	}
}

// On a site with content nothing is written: both images are listed as
// "would change" rows that name the imported file.
func TestSEOImagesExistingSiteOnlyListed_Integration(t *testing.T) {
	d, str := newSEODeps(t)
	ctx := context.Background()
	r := seoImagesRunner(t, d, ModeExisting, Options{})
	if err := r.importSEO(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.mediaStep(ctx); err != nil {
		t.Fatal(err)
	}
	if n := str(`SELECT count(*)::text FROM hatamoto_seo_settings WHERE settings->'social'->>'image' IS NOT NULL`); n != "0" {
		t.Errorf("share image written on a site with content")
	}
	cfg, err := d.Site.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LogoURL != "" {
		t.Errorf("logo written on a site with content: %q", cfg.LogoURL)
	}
	would := seoRowValues(r.res.SEO.Would)
	if would["social.image"] != "/media/b2/og.jpg" || would["kg.logo"] != "/media/a1/logo.png" {
		t.Errorf("would = %+v", r.res.SEO.Would)
	}
}

// With files switched off nothing can be copied: the owner is told why.
func TestSEOImagesWithoutFiles_Integration(t *testing.T) {
	d, _ := newSEODeps(t)
	ctx := context.Background()
	r := seoImagesRunner(t, d, ModeEmpty, Options{SkipMedia: true})
	if err := r.importSEO(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.mediaStep(ctx); err != nil {
		t.Fatal(err)
	}
	var notes []string
	for _, n := range r.res.SEO.NotMapped {
		if strings.Contains(n, "files were not imported") {
			notes = append(notes, n)
		}
	}
	if len(notes) != 2 {
		t.Errorf("not mapped = %q, want the logo and the share image with the reason", r.res.SEO.NotMapped)
	}
}
