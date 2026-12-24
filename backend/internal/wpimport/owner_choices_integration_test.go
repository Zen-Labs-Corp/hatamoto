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

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/taxonomy"
)

// ownerChoicesWXR is an export with two posts in the given categories and one
// page that moves to the given slug.
func ownerChoicesWXR(cat1, cat2, pageSlug string) string {
	post := func(id, slug, cat string) string {
		return `<item><title>Post ` + id + `</title><link>https://woc.example.test/` + slug + `/</link><wp:post_id>` + id + `</wp:post_id><wp:post_name>` + slug + `</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type><category domain="category" nicename="` + cat + `"><![CDATA[` + cat + `]]></category></item>`
	}
	term := func(id, slug string) string {
		return `<wp:category><wp:term_id>` + id + `</wp:term_id><wp:category_nicename>` + slug + `</wp:category_nicename><wp:category_parent></wp:category_parent><wp:cat_name><![CDATA[` + slug + `]]></wp:cat_name></wp:category>`
	}
	return `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><title>Choices</title><link>https://woc.example.test</link><language>en</language><wp:base_site_url>https://woc.example.test</wp:base_site_url>` +
		term("1", "woc-news") + term("2", "woc-tips") + post("1", "woc-one", cat1) + post("2", "woc-two", cat2) +
		`<item><title>Hire</title><link>https://woc.example.test/woc-hire-old/</link><wp:post_id>3</wp:post_id><wp:post_name>` + pageSlug + `</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type></item></channel></rss>`
}

// A second import keeps the categories the owner chose for a post and the
// target of an imported redirect with KeepEdited, lists them without it, and
// still brings what changed in WordPress when the owner changed nothing.
func TestResyncKeepsOwnerChoices_Integration(t *testing.T) {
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
	if tag, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('woc test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'woc test'`) })
	}
	st := NewStore(pool, "https://woc.example.test")
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:woc.example.test:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, st.Ref())
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/woc-%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_terms WHERE slug LIKE 'woc-%'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	run := func(wxr string, opts Options) *Result {
		t.Helper()
		dump, err := ParseWXR(strings.NewReader(wxr), WXROptions{})
		if err != nil {
			t.Fatal(err)
		}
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
	lookup := func(kind, key string) uuid.UUID {
		t.Helper()
		id, ok, err := st.Lookup(ctx, kind, key)
		if err != nil || !ok {
			t.Fatalf("%s %s not mapped: %v %v", kind, key, ok, err)
		}
		return id
	}
	terms := func(post string) string {
		t.Helper()
		list, err := d.Taxonomy.ListTermsForEntity(ctx, lookup(KindEntity, post))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range list {
			out = append(out, x.Slug)
		}
		return strings.Join(out, ",")
	}
	rd := func() *redirect.Redirect {
		t.Helper()
		x, err := d.Redirects.GetRedirect(ctx, lookup(KindRedirect, "/woc-hire-old"))
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	has := func(list []string, part string) bool {
		return slices.ContainsFunc(list, func(s string) bool { return strings.Contains(s, part) })
	}
	first := ownerChoicesWXR("woc-news", "woc-news", "woc-hire")

	run(first, Options{})
	if terms("1") != "woc-news" || !strings.HasPrefix(rd().TargetURL, "/woc-hire") {
		t.Fatalf("first import: terms %q, redirect to %s", terms("1"), rd().TargetURL)
	}
	imported := rd().TargetURL
	if res := run(first, Options{}); len(res.OverwrittenEdits)+len(res.KeptEdits) != 0 {
		t.Fatalf("nothing was changed, but: overwritten %q, kept %q", res.OverwrittenEdits, res.KeptEdits)
	}

	// The owner files post 1 under another category and points the old address
	// of the page elsewhere. WordPress moves post 2.
	own, err := d.Taxonomy.CreateTerm(ctx, taxonomy.CreateTermInput{Kind: taxonomy.KindCategory, Name: "Woc own", Slug: "woc-own"})
	if err != nil {
		t.Fatal(err)
	}
	const elsewhere = "/woc-elsewhere"
	change := func() {
		t.Helper()
		if err := d.Taxonomy.ReplaceEntityTerms(ctx, lookup(KindEntity, "1"), []uuid.UUID{own.ID}); err != nil {
			t.Fatal(err)
		}
		to := elsewhere
		if _, err := d.Redirects.UpdateRedirect(ctx, rd().ID, &redirect.UpdateRedirectInput{TargetURL: &to}); err != nil {
			t.Fatal(err)
		}
	}
	change()
	second := ownerChoicesWXR("woc-news", "woc-tips", "woc-hire")
	for i := range 2 { // kept twice: the second time it is still the owner's
		res := run(second, Options{KeepEdited: true})
		if terms("1") != "woc-own" || rd().TargetURL != elsewhere {
			t.Errorf("keep %d: terms %q, redirect to %s; want the owner's", i, terms("1"), rd().TargetURL)
		}
		if terms("2") != "woc-tips" {
			t.Errorf("keep %d: post 2 has %q, want the change from WordPress", i, terms("2"))
		}
		if !has(res.KeptEdits, `categories and tags of post "Post 1" (1)`) || !has(res.KeptEdits, "redirect /woc-hire-old") || len(res.KeptEdits) != 2 || len(res.OverwrittenEdits) != 0 {
			t.Errorf("keep %d: kept %q, overwritten %q", i, res.KeptEdits, res.OverwrittenEdits)
		}
	}

	res := run(second, Options{})
	if terms("1") != "woc-news" || rd().TargetURL != imported {
		t.Errorf("overwrite: terms %q, redirect to %s", terms("1"), rd().TargetURL)
	}
	if !has(res.OverwrittenEdits, `categories and tags of post "Post 1" (1)`) || !has(res.OverwrittenEdits, "redirect /woc-hire-old, which went to "+elsewhere) || len(res.OverwrittenEdits) != 2 || len(res.KeptEdits) != 0 {
		t.Errorf("overwrite: overwritten %q, kept %q", res.OverwrittenEdits, res.KeptEdits)
	}
	if !slices.Contains(res.Warnings, "1 redirect changed in Hatamoto since the last import was replaced or removed: see the edits this report lists") {
		t.Errorf("warnings %q", res.Warnings)
	}

	// A redirect the owner switched off stays off either way.
	off := false
	if _, err := d.Redirects.UpdateRedirect(ctx, rd().ID, &redirect.UpdateRedirectInput{IsActive: &off}); err != nil {
		t.Fatal(err)
	}
	if res = run(second, Options{KeepEdited: true}); rd().IsActive || !has(res.KeptEdits, "redirect /woc-hire-old") {
		t.Errorf("switched off, keep: active %v, kept %q", rd().IsActive, res.KeptEdits)
	}
	if res = run(second, Options{}); rd().IsActive || len(res.OverwrittenEdits) != 0 {
		t.Errorf("switched off: active %v, overwritten %q", rd().IsActive, res.OverwrittenEdits)
	}

	// The page moves in WordPress: its redirect follows, as nobody changed it here.
	if res = run(ownerChoicesWXR("woc-news", "woc-tips", "woc-rental"), Options{KeepEdited: true}); !strings.HasPrefix(rd().TargetURL, "/woc-rental") || len(res.KeptEdits) != 0 {
		t.Errorf("moved in WordPress: redirect to %s, kept %q", rd().TargetURL, res.KeptEdits)
	}

	// The page comes to the address of a redirect the owner changed: the page wins.
	change()
	res = run(strings.ReplaceAll(ownerChoicesWXR("woc-news", "woc-tips", "woc-hire-old"), "Post 1", "Post one"), Options{KeepEdited: true})
	if _, ok, _ := st.Lookup(ctx, KindRedirect, "/woc-hire-old"); ok || !has(res.OverwrittenEdits, "redirect /woc-hire-old, which was removed") {
		t.Errorf("page at the old address: redirect still there %v, overwritten %q", ok, res.OverwrittenEdits)
	}
	if terms("1") != "woc-own" {
		t.Errorf("terms %q after a change of the title in WordPress, want the owner's", terms("1"))
	}
}
