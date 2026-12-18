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

const slashTargetWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Slash</title><link>https://wps.example.test</link><language>en</language>
 <wp:base_site_url>https://wps.example.test</wp:base_site_url>
 <item><title>Services</title><link>https://wps.example.test/wps-services/</link><wp:post_id>2</wp:post_id><wp:post_name>wps-services</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
</channel></rss>`

// With the trailing slash on, the redirects an import writes point at the
// slash form of the page, so an old address answers with one 301, not two.
func TestRedirectTargetsUseTheTrailingSlash_Integration(t *testing.T) {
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

	if tag, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wps test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'wps test'`) })
	}
	cfg, err := d.Site.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	was := cfg.TrailingSlash()
	if err := d.Site.SetTrailingSlash(ctx, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Site.SetTrailingSlash(ctx, was) })

	const host = "wps.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/wps-%'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	dump, err := ParseWXR(strings.NewReader(slashTargetWXR), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	file := &RedirectsFile{Rules: []RedirectRule{
		{Source: "/wps-old", Target: "https://wps.example.test/wps-services/", Code: 301, Enabled: true, Origin: OriginRedirection},
	}}
	r, err := NewRunner(d, NewStore(pool, "https://"+host), dump, Options{RedirectsFile: file})
	if err != nil {
		t.Fatal(err)
	}
	if r.run, err = r.st.StartRun(ctx, RunRunning, nil); err != nil {
		t.Fatal(err)
	}
	r.state = &SiteState{Mode: ModeExisting}
	for _, step := range []func(context.Context) error{r.prepareSchemas, r.importTerms, r.prepareRedirectRules, r.contentStep, r.linksStep, r.importRedirects, r.importRedirectRules} {
		if err := step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if r.res.Failed != 0 || len(r.res.Errors) > 0 {
		t.Fatalf("failed=%d errors=%+v", r.res.Failed, r.res.Errors)
	}
	// An old address the import moves gets its own redirect the same way.
	if err := r.upsertRedirect(ctx, "/wps-moved", "/wps-services"); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{"/wps-old", "/wps-moved"} {
		list, _, err := d.Redirects.ListRedirects(ctx, redirect.RedirectListParams{Search: src, PerPage: 10})
		if err != nil {
			t.Fatal(err)
		}
		var target string
		for _, x := range list {
			if x.SourcePath == src {
				target = x.TargetURL
			}
		}
		if target != "/wps-services/" {
			t.Errorf("redirect %s -> %q, want /wps-services/", src, target)
		}
	}
}
