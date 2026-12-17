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
)

const socialWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Social</title><link>https://wpo.example.test</link><language>en</language>
 <wp:base_site_url>https://wpo.example.test</wp:base_site_url>
 <item><title>Lawns</title><link>https://wpo.example.test/wpo-lawns/</link><wp:post_id>1</wp:post_id><wp:post_name>wpo-lawns</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>
  <wp:postmeta><wp:meta_key>_yoast_wpseo_title</wp:meta_key><wp:meta_value><![CDATA[Lawn mowing]]></wp:meta_value></wp:postmeta>
  <wp:postmeta><wp:meta_key>_yoast_wpseo_metadesc</wp:meta_key><wp:meta_value><![CDATA[Mowing every week.]]></wp:meta_value></wp:postmeta>
  <wp:postmeta><wp:meta_key>_yoast_wpseo_opengraph-title</wp:meta_key><wp:meta_value><![CDATA[Book a mow this week]]></wp:meta_value></wp:postmeta>
  <wp:postmeta><wp:meta_key>_yoast_wpseo_opengraph-description</wp:meta_key><wp:meta_value><![CDATA[Striped lawns, tidy edges.]]></wp:meta_value></wp:postmeta>
 </item>
 <item><title>Hedges</title><link>https://wpo.example.test/wpo-hedges/</link><wp:post_id>2</wp:post_id><wp:post_name>wpo-hedges</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>
  <wp:postmeta><wp:meta_key>_yoast_wpseo_title</wp:meta_key><wp:meta_value><![CDATA[Hedges]]></wp:meta_value></wp:postmeta>
 </item>
</channel></rss>`

// The social title and description set in Yoast land in og_title and
// og_description, which the SEO panel edits and the page head prints.
func TestImportSEOSocial_Integration(t *testing.T) {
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
	if tag, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wpo test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'wpo test'`) })
	}
	const host = "wpo.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
	}
	cleanup()
	t.Cleanup(cleanup)

	dump, err := ParseWXR(strings.NewReader(socialWXR), WXROptions{})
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
	for _, step := range []func(context.Context) error{r.prepareSchemas, r.importTerms, r.contentStep} {
		if err := step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if r.res.Failed != 0 || len(r.res.Errors) > 0 {
		t.Fatalf("failed=%d errors=%+v", r.res.Failed, r.res.Errors)
	}
	og := func(wpID string) (title, desc string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT coalesce(attributes->>'og_title',''), coalesce(attributes->>'og_description','') FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%' AND metadata->'wordpress'->>'id' = $1`, wpID).Scan(&title, &desc); err != nil {
			t.Fatal(err)
		}
		return
	}
	if ti, de := og("1"); ti != "Book a mow this week" || de != "Striped lawns, tidy edges." {
		t.Errorf("page 1: og_title %q, og_description %q", ti, de)
	}
	if ti, de := og("2"); ti != "" || de != "" {
		t.Errorf("page 2 has no social values but got %q / %q", ti, de)
	}
}
