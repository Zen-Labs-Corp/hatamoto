//go:build integration

package wpimport

import (
	"context"
	"io"
	"log/slog"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/firstboot"
	"hatamoto.dev/core/internal/jsonx"
)

// starterHomeWXR is a WordPress site whose front page is a page with the slug
// "home" (the usual setup), plus an About page.
const starterHomeWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Old site</title><link>https://sh.example.test</link><language>en</language>
 <wp:base_site_url>https://sh.example.test</wp:base_site_url><wp:base_blog_url>https://sh.example.test</wp:base_blog_url>
 <item><title>Welcome to the bakery</title><link>https://sh.example.test/</link><wp:post_id>2</wp:post_id><wp:post_name>SLUG</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>
  <content:encoded><![CDATA[<p>Fresh bread every morning.</p>]]></content:encoded></item>
 <item><title>About</title><link>https://sh.example.test/sh-about/</link><wp:post_id>3</wp:post_id><wp:post_name>sh-about</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>
  <content:encoded><![CDATA[<p>About us.</p>]]></content:encoded></item>
</channel></rss>`

// The WordPress front page takes over the untouched first-boot home page of an
// empty site, instead of landing at /home-2/ while "This site is up and
// running" stays public at /home/. An edited starter home is the owner's page
// and gives nothing up.
func TestFrontPageReplacesTheStarterHome_Integration(t *testing.T) {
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

	if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('Starter Test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	var home0 *uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT homepage_entity_id FROM hatamoto_site_config`).Scan(&home0); err != nil {
		t.Fatal(err)
	}
	var taken int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_entities WHERE slug IN ('home', 'home-2', 'sh-front')`).Scan(&taken); err != nil {
		t.Fatal(err)
	}
	if taken > 0 {
		t.Skip("the test database already has a page at home, home-2 or sh-front")
	}
	const host = "sh.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `UPDATE hatamoto_site_config SET homepage_entity_id = $1`, home0)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%' OR slug IN ('home', 'home-2', 'sh-front')`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
		d.Site.Invalidate()
	}
	cleanup()
	t.Cleanup(cleanup)

	// seed writes the first-boot home page the way app.firstBoot does.
	seed := func(t *testing.T, headline string) uuid.UUID {
		t.Helper()
		doc := firstboot.HomeDoc("Starter Test")
		if headline != "" {
			doc = firstboot.HomeDoc(headline) // an owner who retyped the headline
		}
		raw, err := jsonx.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `
			INSERT INTO hatamoto_entities (schema_id, name, slug, status, attributes, published_at)
			SELECT s.id, 'Starter Test', 'home', 'published',
			       jsonb_build_object('page_doc', $1::jsonb, 'content', '<p>This site is up and running.</p>'), now()
			FROM hatamoto_entity_schemas s WHERE s.slug = 'page'
			RETURNING id`, raw).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	run := func(t *testing.T, slug string) *Runner {
		t.Helper()
		dump, err := ParseWXR(strings.NewReader(strings.Replace(starterHomeWXR, "SLUG", slug, 1)), WXROptions{})
		if err != nil {
			t.Fatal(err)
		}
		r, err := NewRunner(d, NewStore(pool, "https://"+host), dump, Options{NoDesignLive: true})
		if err != nil {
			t.Fatal(err)
		}
		if r.run, err = r.st.StartRun(ctx, RunRunning, nil); err != nil {
			t.Fatal(err)
		}
		// The schema step would also rewrite the URL patterns of the shared
		// database; the content step only needs the type map.
		r.state = &SiteState{Mode: ModeEmpty, Starter: 1}
		r.schemaOf["post"], r.schemaOf["page"] = "post", "page"
		for _, step := range []func(context.Context) error{r.contentStep, r.linksStep, r.finish} {
			if err := step(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if r.res.Failed != 0 || len(r.res.Errors) > 0 {
			t.Fatalf("failed=%d errors=%+v", r.res.Failed, r.res.Errors)
		}
		d.Site.Invalidate()
		return r
	}
	type page struct {
		id         uuid.UUID
		name, slug string
		attrs      map[string]any
	}
	pages := func(t *testing.T) map[string]page {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT id, name, slug, attributes FROM hatamoto_entities WHERE slug IN ('home', 'home-2', 'sh-front', 'sh-about')`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]page{}
		for rows.Next() {
			var p page
			var raw []byte
			if err := rows.Scan(&p.id, &p.name, &p.slug, &raw); err != nil {
				t.Fatal(err)
			}
			if err := jsonx.Unmarshal(raw, &p.attrs); err != nil {
				t.Fatal(err)
			}
			out[p.slug] = p
		}
		return out
	}
	slugs := func(m map[string]page) []string {
		out := make([]string, 0, len(m))
		for s := range m {
			out = append(out, s)
		}
		sort.Strings(out)
		return out
	}
	homepage := func(t *testing.T) uuid.UUID {
		t.Helper()
		cfg, err := d.Site.Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return cfg.HomepageEntityID
	}

	t.Run("front page with the slug home takes the starter's place", func(t *testing.T) {
		cleanup()
		starter := seed(t, "")
		r := run(t, "home")
		got := pages(t)
		if _, dup := got["home-2"]; dup {
			t.Fatalf("the front page was imported beside the starter home as home-2: %v", slugs(got))
		}
		h, ok := got["home"]
		if !ok || h.id != starter {
			t.Fatalf("home page %s (found: %v), want the starter page %s updated in place", h.id, ok, starter)
		}
		if h.name != "Welcome to the bakery" || h.attrs["page_doc"] != nil || !strings.Contains(h.attrs["content"].(string), "Fresh bread") {
			t.Errorf("home page %q (layout kept: %v), want the WordPress page without the starter layout", h.name, h.attrs["page_doc"] != nil)
		}
		if homepage(t) != starter {
			t.Errorf("home page setting = %s, want %s", homepage(t), starter)
		}
		for _, w := range r.res.Warnings {
			if strings.Contains(w, "numbered slug") {
				t.Errorf("nothing was renamed, but the report says: %s", w)
			}
		}
		if r.res.Created != 2 || r.res.Updated != 0 {
			t.Errorf("created %d, updated %d; want 2 new (the takeover counts as new)", r.res.Created, r.res.Updated)
		}

		// A re-sync finds it by its key and changes nothing else.
		run(t, "home")
		again := pages(t)
		if len(again) != 2 || again["home"].id != starter {
			t.Errorf("after a re-sync: %v", slugs(again))
		}
	})

	t.Run("front page with another slug takes it too", func(t *testing.T) {
		cleanup()
		starter := seed(t, "")
		run(t, "sh-front")
		got := pages(t)
		if _, left := got["home"]; left {
			t.Errorf("the starter home stayed at /home/: %v", slugs(got))
		}
		if f := got["sh-front"]; f.id != starter || homepage(t) != starter {
			t.Errorf("front page %s, home page setting %s; want the starter page %s", f.id, homepage(t), starter)
		}
	})

	t.Run("an edited starter home is the owner's", func(t *testing.T) {
		cleanup()
		mine := seed(t, "My own headline")
		r := run(t, "home")
		got := pages(t)
		if h := got["home"]; h.id != mine || h.attrs["page_doc"] == nil {
			t.Errorf("the edited home page was changed: %s %q (layout kept: %v)", h.id, h.name, h.attrs["page_doc"] != nil)
		}
		if _, ok := got["home-2"]; !ok {
			t.Errorf("the front page should give way to the owner's page: %v", slugs(got))
		}
		want := `1 item was saved under a numbered slug because its slug is taken on this site: page "Welcome to the bakery" home -> home-2`
		if !slices.Contains(r.res.Warnings, want) {
			t.Errorf("warnings %q, want %q", r.res.Warnings, want)
		}
	})
}
