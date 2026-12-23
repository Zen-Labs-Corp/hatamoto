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
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/seopanel"
)

const nofollowWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Robots</title><link>https://wpn.example.test</link><language>en</language>
 <wp:base_site_url>https://wpn.example.test</wp:base_site_url>
 <item><title>Thank You</title><link>https://wpn.example.test/wpn-thanks/</link><wp:post_id>1</wp:post_id><wp:post_name>wpn-thanks</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>
  <wp:postmeta><wp:meta_key>rank_math_robots</wp:meta_key><wp:meta_value><![CDATA[a:2:{i:0;s:7:"noindex";i:1;s:8:"nofollow";}]]></wp:meta_value></wp:postmeta>
 </item>
 <item><title>Partners</title><link>https://wpn.example.test/wpn-partners/</link><wp:post_id>2</wp:post_id><wp:post_name>wpn-partners</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>
  <wp:postmeta><wp:meta_key>rank_math_robots</wp:meta_key><wp:meta_value><![CDATA[a:2:{i:0;s:5:"index";i:1;s:8:"nofollow";}]]></wp:meta_value></wp:postmeta>
 </item>
 <item><title>About</title><link>https://wpn.example.test/wpn-about/</link><wp:post_id>3</wp:post_id><wp:post_name>wpn-about</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>
  <wp:postmeta><wp:meta_key>rank_math_robots</wp:meta_key><wp:meta_value><![CDATA[a:1:{i:0;s:5:"index";}]]></wp:meta_value></wp:postmeta>
 </item>
</channel></rss>`

// Rank Math "nofollow, noindex" on a page printed "noindex,follow" after the
// move: the nofollow was dropped. It now lands in the SEO panel's robots
// value, and the page prints "noindex,nofollow".
func TestImportSEONoFollow_Integration(t *testing.T) {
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
	if tag, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wpn test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'wpn test'`) })
	}
	const host = "wpn.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
	}
	cleanup()
	t.Cleanup(cleanup)

	dump, err := ParseWXR(strings.NewReader(nofollowWXR), WXROptions{})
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
	robots := func(wpID string) string {
		t.Helper()
		var raw []byte
		if err := pool.QueryRow(ctx, `SELECT attributes FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%' AND metadata->'wordpress'->>'id' = $1`, wpID).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := jsonx.Unmarshal(raw, &m, jsonx.StoredLoose); err != nil {
			t.Fatal(err)
		}
		a := seopanel.FromAttrs(m)
		d := seo.Directives{NoFollow: a.NoFollow}
		return seo.ComposeRobots(d, nil, a.NoIndex)
	}
	for id, want := range map[string]string{"1": "noindex,nofollow", "2": "index,nofollow,max-image-preview:large", "3": "index,follow,max-image-preview:large"} {
		if got := robots(id); got != want {
			t.Errorf("page %s prints robots %q, want %q", id, got, want)
		}
	}
}
