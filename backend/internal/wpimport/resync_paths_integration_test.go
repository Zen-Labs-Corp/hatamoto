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
	"hatamoto.dev/core/internal/taxonomy"
)

// A second import must not take away what the first one and the owner made: old
// addresses of items it does not hold, and edits of a category.
func TestResyncKeepsOldAddresses_Integration(t *testing.T) {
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
	const host = "wps.example.test"
	st := NewStore(pool, "https://"+host)
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, st.Ref())
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '%wps-%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_terms WHERE slug LIKE 'wps-%'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	item := func(id, typ, link, slug string) Item {
		return Item{ID: id, Type: typ, Status: wpPublish, Slug: slug, Title: "Item " + id, Content: "<p>Text.</p>", Link: "https://" + host + link, Date: time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)}
	}
	post, page := item("1", "post", "/wps-old/wps-report/", "wps-report"), item("2", "page", "/wps-old/wps-hire/", "wps-hire")
	cat := Term{Taxonomy: "category", Slug: "wps-news", Name: "News", Link: "https://" + host + "/category/wps-news/"}
	run := func(opts Options, terms []Term, items ...Item) *Result {
		t.Helper()
		r, err := NewRunner(d, st, &Dump{Site: Site{URL: "https://" + host, Title: "T"}, Terms: terms, Items: items}, opts)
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
		return r.res
	}
	active := func(path string) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM hatamoto_redirects WHERE source_path = $1 AND is_active`, path).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	run(Options{}, []Term{cat}, post, page)
	if active("/wps-old/wps-report") != 1 || active("/wps-old/wps-hire") != 1 {
		t.Fatal("the first import made no redirects")
	}

	// The pages only: the posts keep their old addresses.
	if res := run(Options{}, nil, page); res.RedirectsRemoved != 0 || active("/wps-old/wps-report") != 1 {
		t.Errorf("pages only: %d redirects removed", res.RedirectsRemoved)
	}

	// The redirect of a rename goes away when the import restores the old name.
	postID, _, _ := st.Lookup(ctx, KindEntity, "1")
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_entities SET slug = 'wps-renamed', updated_at = now() WHERE id = $1`, postID); err != nil {
		t.Fatal(err)
	}
	if err := d.Redirects.MoveEntityPaths(ctx, []redirect.PathMove{{From: "/blog/wps-report", To: "/blog/wps-renamed"}}); err != nil {
		t.Fatal(err)
	}
	run(Options{}, []Term{cat}, post, page)
	if active("/blog/wps-report") != 0 {
		t.Error("the redirect of the rename still hides /blog/wps-report")
	}

	// A category: kept with KeepEdited, else overwritten and listed.
	id, _, _ := st.Lookup(ctx, KindTerm, "category:wps-news")
	edit := func() {
		t.Helper()
		if _, err := d.Taxonomy.UpdateTerm(ctx, taxonomy.UpdateTermInput{ID: id, Name: "River news", Slug: "wps-river"}); err != nil {
			t.Fatal(err)
		}
	}
	edit()
	for range 2 { // the second run still knows
		if res := run(Options{KeepEdited: true}, []Term{cat}, post, page); !slices.Contains(res.KeptEdits, `category "News"`) {
			t.Errorf("KeptEdits = %q", res.KeptEdits)
		}
	}
	if tm, err := d.Taxonomy.GetTerm(ctx, id); err != nil || tm.Name != "River news" || tm.Slug != "wps-river" {
		t.Errorf("term = %+v %v, want the owner's", tm, err)
	}
	if res := run(Options{}, []Term{cat}, post, page); !slices.Contains(res.OverwrittenEdits, `category "News"`) {
		t.Errorf("OverwrittenEdits = %q", res.OverwrittenEdits)
	}
	if res := run(Options{}, []Term{cat}, post, page); len(res.OverwrittenEdits) != 0 {
		t.Errorf("nothing was edited: %q", res.OverwrittenEdits)
	}

	// A category the owner deleted stays deleted, without an error.
	if err := d.Taxonomy.DeleteTerm(ctx, id); err != nil {
		t.Fatal(err)
	}
	if res := run(Options{}, []Term{cat}, post, page); !slices.Contains(res.KeptDeleted, `category "News"`) {
		t.Errorf("KeptDeleted = %q", strings.Join(res.KeptDeleted, ", "))
	}
	run(Options{RestoreDeleted: true}, []Term{cat}, post, page)
	if tm, err := d.Taxonomy.GetTermBySlug(ctx, "category", "wps-news"); err != nil || tm.ID == id {
		t.Errorf("restored term = %+v %v", tm, err)
	}
}
