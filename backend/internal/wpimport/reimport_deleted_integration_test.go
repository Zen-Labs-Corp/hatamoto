//go:build integration

package wpimport

import (
	"context"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/redirect"
)

const reimportDeletedHead = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
 <title>Deleted</title><link>https://wpd.example.test</link><language>en</language>
 <wp:base_site_url>https://wpd.example.test</wp:base_site_url>
 <item><title>Old offer</title><link>https://wpd.example.test/wpd-old-offer/</link><wp:post_id>1</wp:post_id><wp:post_name>wpd-old-offer</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
 <item><title>Spring news</title><link>https://wpd.example.test/wpd-spring-news/</link><wp:post_id>2</wp:post_id><wp:post_name>wpd-spring-news</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type></item>
 <item><title>Moved</title><link>https://wpd.example.test/wpd-moved-old/</link><wp:post_id>3</wp:post_id><wp:post_name>wpd-moved</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
`

const reimportDeletedChild = ` <item><title>Child</title><link>https://wpd.example.test/wpd-old-offer/wpd-child/</link><wp:post_id>4</wp:post_id><wp:post_name>wpd-child</wp:post_name><wp:post_parent>1</wp:post_parent><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item>
`

const reimportDeletedTail = `</channel></rss>`

// A re-import does not bring back an imported page, post or redirect the owner
// deleted; RestoreDeleted creates them again without a duplicate.
func TestReimportDeleted_Integration(t *testing.T) {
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

	if tag, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wpd test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'wpd test'`) })
	}

	const host = "wpd.example.test"
	st := NewStore(pool, "https://"+host)
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, st.Ref())
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/wpd-%'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	parse := func(wxr string) *Dump {
		t.Helper()
		dump, err := ParseWXR(strings.NewReader(wxr), WXROptions{})
		if err != nil {
			t.Fatal(err)
		}
		return dump
	}
	plain := parse(reimportDeletedHead + reimportDeletedTail)
	withChild := parse(reimportDeletedHead + reimportDeletedChild + reimportDeletedTail)

	run := func(dump *Dump, opts Options) *Result {
		t.Helper()
		r, err := NewRunner(d, st, dump, opts)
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
		return r.res
	}
	const where = `metadata->>'import_key' LIKE 'wp:` + host + `:%' AND metadata->'wordpress'->>'id' = $1`
	count := func(wpID string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_entities WHERE `+where, wpID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	redirectCount := func(path string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_redirects WHERE source_path = $1`, path).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	warned := func(res *Result, part string) bool {
		return slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, part) })
	}

	// Run 1 imports everything, page 3 with a redirect from its old address.
	if res := run(plain, Options{}); res.Created != 3 {
		t.Fatalf("first run created %d, want 3", res.Created)
	}
	id1, ok, err := st.Lookup(ctx, KindEntity, "1")
	if err != nil || !ok {
		t.Fatalf("entity 1 not mapped: %v %v", ok, err)
	}
	rid, ok, err := st.Lookup(ctx, KindRedirect, "/wpd-moved-old")
	if err != nil || !ok {
		t.Fatalf("redirect not mapped: %v %v", ok, err)
	}

	// The owner deletes the page and the redirect.
	if err := d.Entities.DeleteEntity(ctx, id1); err != nil {
		t.Fatal(err)
	}
	if err := d.Redirects.DeleteRedirect(ctx, rid); err != nil {
		t.Fatal(err)
	}

	for _, keep := range []bool{false, true} {
		res := run(plain, Options{KeepEdited: keep})
		if res.Created != 0 || count("1") != 0 || redirectCount("/wpd-moved-old") != 0 {
			t.Fatalf("keep=%v: created=%d entity=%d redirect=%d, want all 0", keep, res.Created, count("1"), redirectCount("/wpd-moved-old"))
		}
		for _, want := range []string{`page "Old offer" (1)`, "redirect /wpd-moved-old"} {
			if !slices.Contains(res.KeptDeleted, want) {
				t.Errorf("keep=%v: KeptDeleted %q lacks %q", keep, res.KeptDeleted, want)
			}
		}
		if !warned(res, "were not brought back") {
			t.Errorf("keep=%v: no kept_deleted warning in %q", keep, res.Warnings)
		}
		if _, ok, _ := st.Lookup(ctx, KindEntity, "1"); !ok {
			t.Errorf("keep=%v: the id map row of entity 1 was dropped", keep)
		}
	}

	// RestoreDeleted creates both again and repoints the id map.
	res := run(plain, Options{RestoreDeleted: true})
	if res.Created != 1 || count("1") != 1 || redirectCount("/wpd-moved-old") != 1 || len(res.KeptDeleted) != 0 {
		t.Fatalf("restore: created=%d entity=%d redirect=%d kept=%q", res.Created, count("1"), redirectCount("/wpd-moved-old"), res.KeptDeleted)
	}
	var newID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM hatamoto_entities WHERE `+where, "1").Scan(&newID); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := st.Lookup(ctx, KindEntity, "1"); got.String() != newID || got == id1 {
		t.Errorf("id map points at %s, want the new entity %s", got, newID)
	}
	res = run(plain, Options{})
	if res.Created != 0 || len(res.KeptDeleted) != 0 || count("1") != 1 {
		t.Fatalf("after restore: created=%d kept=%q entity=%d", res.Created, res.KeptDeleted, count("1"))
	}

	// The owner retires page 3 and points its old address somewhere else: the
	// redirect stays as they set it.
	id3, _, _ := st.Lookup(ctx, KindEntity, "3")
	if err := d.Entities.DeleteEntity(ctx, id3); err != nil {
		t.Fatal(err)
	}
	rid3, ok, err := st.Lookup(ctx, KindRedirect, "/wpd-moved-old")
	if err != nil || !ok {
		t.Fatalf("redirect not mapped: %v %v", ok, err)
	}
	const elsewhere = "/wpd-elsewhere"
	if _, err := d.Redirects.UpdateRedirect(ctx, rid3, &redirect.UpdateRedirectInput{TargetURL: &[]string{elsewhere}[0]}); err != nil {
		t.Fatal(err)
	}
	res = run(plain, Options{})
	var target string
	if err := pool.QueryRow(ctx, `SELECT target_url FROM hatamoto_redirects WHERE source_path = '/wpd-moved-old'`).Scan(&target); err != nil || target != elsewhere || res.RedirectsRemoved != 0 {
		t.Fatalf("retired page: redirect target=%q err=%v removed=%d, want %q kept", target, err, res.RedirectsRemoved, elsewhere)
	}
	if _, ok, _ := st.Lookup(ctx, KindRedirect, "/wpd-moved-old"); !ok {
		t.Error("the id map row of the kept redirect was dropped")
	}

	// A new child of a page the owner deleted imports at the top level.
	newID1, _, _ := st.Lookup(ctx, KindEntity, "1")
	if err := d.Entities.DeleteEntity(ctx, newID1); err != nil {
		t.Fatal(err)
	}
	res = run(withChild, Options{})
	var orphan bool
	if err := pool.QueryRow(ctx, `SELECT parent_id IS NULL FROM hatamoto_entities WHERE `+where, "4").Scan(&orphan); err != nil {
		t.Fatal(err)
	}
	if res.Created != 1 || count("4") != 1 || !orphan || !warned(res, "1 items were imported without their parent page") {
		t.Fatalf("child: created=%d count=%d noParent=%v warnings=%q", res.Created, count("4"), orphan, res.Warnings)
	}
}
