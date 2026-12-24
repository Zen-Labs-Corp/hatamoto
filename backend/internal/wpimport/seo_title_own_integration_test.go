//go:build integration

package wpimport

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/seo"
)

// An import over REST reads each page's rendered <title>. When this site has
// the old site's name, pages whose title the owner never set must not get a
// fixed SEO title, and a title the owner wrote keeps only the owner's part:
// the new site adds its own name. When this site has another name, every
// title is kept whole and exact, so the move changes none of them.
func TestImportRenderedTitles_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	d := NewDeps(db, DepsConfig{MediaDir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(d.Close)
	pool := db.Pool()
	if tag, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wpt test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'wpt test'`) })
	}
	const host = "wpt.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_seo_settings`)
		d.SEO.Invalidate()
	}
	cleanup()
	t.Cleanup(cleanup)
	// What the SEO step writes from a Rank Math settings file: its separator
	// and the post type's title template.
	if err := d.SEO.Merge(ctx, func(s *seo.Settings) {
		s.Separator = "•"
		s.Types = map[string]seo.TypeTemplates{"post": {Title: "%title% %sep% Garden Tips %sep% %sitename%"}}
	}); err != nil {
		t.Fatal(err)
	}

	const site = "Tallowbrook Garden Care"
	var oldName string
	if err := pool.QueryRow(ctx, `SELECT company_name FROM hatamoto_site_config LIMIT 1`).Scan(&oldName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `UPDATE hatamoto_site_config SET company_name = $1`, oldName)
		d.Site.Invalidate()
	})
	page := func(id, slug, title, rendered string) Item {
		return Item{ID: id, Type: "page", Status: "publish", Slug: slug, Title: title, Link: "https://" + host + "/" + slug + "/",
			Content: "<p>" + title + "</p>", SEO: SEO{Title: rendered, Source: "rankmath"}}
	}
	type stored struct {
		title string
		exact bool
	}
	run := func(siteName string) map[string]stored {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE hatamoto_site_config SET company_name = $1`, siteName); err != nil {
			t.Fatal(err)
		}
		d.Site.Invalidate()
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
		dump := &Dump{Site: Site{URL: "https://" + host, Title: site}, Items: []Item{
			page("1", "wpt-about", "About Us", "About Us • "+site),
			page("2", "wpt-lawns", "Lawn Mowing", "Lawn Mowing Service • "+site),
			page("3", "wpt-home", "Home", "Garden Care and Lawn Mowing on the North Side"),
			page("5", "wpt-contact", "Contact", "Contact | "+site),
			{ID: "4", Type: "post", Status: "publish", Slug: "wpt-mulch", Title: "A simple guide to mulch", Link: "https://" + host + "/wpt-mulch/",
				Content: "<p>Mulch.</p>", SEO: SEO{Title: "A simple guide to mulch • Garden Tips • " + site, Source: "rankmath"}},
		}}
		markRenderedTitles(dump)
		r, err := NewRunner(d, NewStore(pool, "https://"+host), dump, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if r.run, err = r.st.StartRun(ctx, RunRunning, nil); err != nil {
			t.Fatal(err)
		}
		r.state = &SiteState{Mode: ModeExisting}
		for _, step := range []func(context.Context) error{r.prepareSchemas, r.importTerms, r.contentStep} {
			if err := step(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if r.res.Failed != 0 || len(r.res.Errors) > 0 {
			t.Fatalf("failed=%d errors=%+v", r.res.Failed, r.res.Errors)
		}
		out := map[string]stored{}
		for _, id := range []string{"1", "2", "3", "4", "5"} {
			var st stored
			if err := pool.QueryRow(ctx, `SELECT coalesce(attributes->>'meta_title',''), coalesce((attributes->>'meta_title_exact')::bool, false) FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%' AND metadata->'wordpress'->>'id' = $1`, id).Scan(&st.title, &st.exact); err != nil {
				t.Fatal(err)
			}
			out[id] = st
		}
		return out
	}
	check := func(name string, got, want map[string]stored) {
		t.Helper()
		for id, w := range want {
			if g := got[id]; g != w {
				t.Errorf("%s, item %s: meta_title %q exact %v, want %q exact %v", name, id, g.title, g.exact, w.title, w.exact)
			}
		}
	}

	// This site has the old site's name: the titles follow the site.
	check("same name", run(site), map[string]stored{
		"1": {"", false},                    // the plugin's default
		"2": {"Lawn Mowing Service", false}, // the owner's words; the new site adds " • <site name>"
		"3": {"Garden Care and Lawn Mowing on the North Side", true},
		"4": {"", false}, // the post type's template, which the new site has too
		// Another separator than this site's: kept, so the page prints the
		// same title (the site name is already in it).
		"5": {"Contact | " + site, false},
	})

	// This site has another name (here the organization name the SEO plugin
	// gave): following the site would change every title, so each is kept as
	// the old site printed it.
	check("another name", run(site+" Pty Ltd"), map[string]stored{
		"1": {"About Us • " + site, true},
		"2": {"Lawn Mowing Service • " + site, true},
		"3": {"Garden Care and Lawn Mowing on the North Side", true},
		"4": {"A simple guide to mulch • Garden Tips • " + site, true},
		"5": {"Contact | " + site, true},
	})
}
