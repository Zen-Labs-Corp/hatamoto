//go:build integration

package wpimport

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/redirect"
)

const serverPathsWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Kept</title><link>https://wpk.example.test</link><language>en</language>
 <wp:base_site_url>https://wpk.example.test</wp:base_site_url>
 <item><title>API</title><link>https://wpk.example.test/api/</link><wp:post_id>2</wp:post_id><wp:post_name>api</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
 <item><title>Docs</title><link>https://wpk.example.test/api/docs/</link><wp:post_id>3</wp:post_id><wp:post_parent>2</wp:post_parent><wp:post_name>docs</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
 <item><title>Media</title><link>https://wpk.example.test/media/</link><wp:post_id>4</wp:post_id><wp:post_name>media</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
 <item><title>Links</title><link>https://wpk.example.test/wpk-links/</link><content:encoded><![CDATA[<p><a href="https://wpk.example.test/api/docs/">docs</a> <a href="/media/">media</a></p>]]></content:encoded><wp:post_id>5</wp:post_id><wp:post_name>wpk-links</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
</channel></rss>`

// A page at an address the server keeps gets a free one, its children follow,
// links point there, no dead redirect is written and the report names both.
// A second run changes nothing.
func TestPagesAtServerPathsGetAFreeAddress_Integration(t *testing.T) {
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
	if tag, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wpk test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'wpk test'`) })
	}
	const host = "wpk.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/api%'`)
	}
	cleanup()
	t.Cleanup(cleanup)
	// Child pages need the {path} pattern an import sets on an empty site.
	var was string
	if err := pool.QueryRow(ctx, `SELECT coalesce(settings::text, '{}') FROM hatamoto_entity_schemas WHERE slug = 'page'`).Scan(&was); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_entity_schemas SET settings = coalesce(settings, '{}') || '{"url_pattern":"/{path}"}' WHERE slug = 'page'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `UPDATE hatamoto_entity_schemas SET settings = $1::jsonb WHERE slug = 'page'`, was)
	})

	run := func() *Runner {
		t.Helper()
		dump, err := ParseWXR(strings.NewReader(serverPathsWXR), WXROptions{})
		if err != nil {
			t.Fatal(err)
		}
		r, err := NewRunner(d, NewStore(pool, "https://"+host), dump, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if r.run, err = r.st.StartRun(ctx, RunRunning, nil); err != nil {
			t.Fatal(err)
		}
		r.state = &SiteState{Mode: ModeExisting}
		for _, step := range []func(context.Context) error{r.prepareSchemas, r.importTerms, r.contentStep, r.linksStep, r.importRedirects} {
			if err := step(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if r.res.Failed != 0 || len(r.res.Errors) > 0 {
			t.Fatalf("failed=%d errors=%+v", r.res.Failed, r.res.Errors)
		}
		return r
	}
	for _, pass := range []string{"first run", "second run"} {
		r := run()
		for id, want := range map[string]string{"2": "/api-page", "3": "/api-page/docs", "4": "/media"} {
			if got := r.infos[id].newPath; got != want {
				t.Errorf("%s: item %s is at %s, want %s", pass, id, got, want)
			}
		}
		var body string
		if err := pool.QueryRow(ctx, `SELECT attributes->>'content' FROM hatamoto_entities WHERE id = $1`, r.infos["5"].ent.ID).Scan(&body); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(body, r.infos["3"].ent.ID.String()) || strings.Contains(body, `"/api/docs`) {
			t.Errorf("%s: the link does not follow the page: %s", pass, body)
		}
		got := map[string]string{}
		for _, c := range r.res.URLConflicts {
			got[c.URL] = c.Reason
		}
		if len(got) != 2 || !strings.Contains(got["/api"], "/api-page") || !strings.Contains(got["/api/docs"], "/api-page/docs") {
			t.Errorf("%s: report = %v", pass, got)
		}
		list, _, err := d.Redirects.ListRedirects(ctx, redirect.RedirectListParams{Search: "/api", PerPage: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 0 {
			t.Errorf("%s: %d redirects that can never run", pass, len(list))
		}
	}
}
