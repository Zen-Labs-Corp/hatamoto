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
	"unicode/utf8"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/redirect"
)

const nonLatinWXR = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Scripts</title><link>https://nls.example.test</link><language>en</language>
 <wp:base_site_url>https://nls.example.test</wp:base_site_url>
 <item><title>自行车维修指南</title><link>https://nls.example.test/%e8%87%aa%e8%a1%8c%e8%bd%a6%e7%bb%b4%e4%bf%ae%e6%8c%87%e5%8d%97/</link><wp:post_id>54</wp:post_id><wp:post_name><![CDATA[%e8%87%aa%e8%a1%8c%e8%bd%a6%e7%bb%b4%e4%bf%ae%e6%8c%87%e5%8d%97]]></wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type><wp:post_date_gmt>2026-07-03 01:00:00</wp:post_date_gmt><content:encoded><![CDATA[<p>我们提供链条、刹车和轮组的维修服务。</p>]]></content:encoded></item>
 <item><title>` + longTitle + `</title><link>https://nls.example.test/nls-long-title/</link><wp:post_id>56</wp:post_id><wp:post_name>nls-long-title</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type><wp:post_date_gmt>2026-07-05 01:00:00</wp:post_date_gmt><content:encoded><![CDATA[<p>A post with a long title.</p>]]></content:encoded></item>
</channel></rss>`

const longTitle = "The very long title of a post that keeps going because the writer wanted every search phrase in it: road bikes, gravel bikes, e-bikes, kids bikes, tune-ups, wheel builds, bike fitting, tubeless set-up, brake bleeds, chain replacement, and a summer sale that ends soon"

// A post titled in Chinese and a post with a 267-character title both used to
// fail ("slug is empty", and a raw "value too long" database error), so their
// content was lost. Both are imported now, and the old address of the Chinese
// post forwards to its new one.
func TestImportNonLatinAndLongTitles_Integration(t *testing.T) {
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
	if tag, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('nls test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'nls test'`) })
	}

	const host = "nls.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE target_url LIKE '%post-54%'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	dump, err := ParseWXR(strings.NewReader(nonLatinWXR), WXROptions{})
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
	for _, step := range []func(context.Context) error{r.prepareSchemas, r.importTerms, r.prepareRedirectRules, r.contentStep, r.linksStep, r.importRedirects} {
		if err := step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.res.Errors) > 0 {
		t.Fatalf("items failed: %+v", r.res.Errors)
	}
	cn, ok := r.infos["54"]
	if !ok || cn.ent == nil || cn.ent.Slug != "post-54" || cn.ent.Name != "自行车维修指南" {
		t.Fatalf("Chinese post: %+v, want an entity with slug post-54 and its title", cn)
	}
	long, ok := r.infos["56"]
	if !ok || long.ent == nil || utf8.RuneCountInString(long.ent.Name) > 255 || !strings.HasPrefix(longTitle, long.ent.Name) {
		t.Fatalf("long title post: %+v, want an entity with the title cut to 255 characters", long)
	}
	var warned bool
	for _, w := range r.res.Warnings {
		warned = warned || strings.Contains(w, "post 56") && strings.Contains(w, "shortened")
	}
	if !warned {
		t.Errorf("no warning names the shortened title: %q", r.res.Warnings)
	}
	list, _, err := d.Redirects.ListRedirects(ctx, redirect.RedirectListParams{Search: "post-54", PerPage: 10})
	if err != nil {
		t.Fatal(err)
	}
	var from string
	for _, x := range list {
		if strings.HasSuffix(strings.TrimSuffix(x.TargetURL, "/"), "/post-54") {
			from = x.SourcePath
		}
	}
	if from != "/自行车维修指南" {
		t.Errorf("redirect to the Chinese post comes from %q, want /自行车维修指南", from)
	}
}
