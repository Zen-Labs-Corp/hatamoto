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
	"hatamoto.dev/core/internal/taxonomy"
)

// WooCommerce's product categories kept their WordPress address
// (/product-category/bikes/) instead of moving to /product_cat/bikes/ with a
// redirect, and a re-run of an earlier import keeps the kind it made then.
func TestCustomTaxonomyKeepsWordPressAddress_Integration(t *testing.T) {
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
	const host = "taxbase.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_terms WHERE kind IN ('product-category', 'product_cat', 'region') AND slug LIKE 'tb-%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
	}
	cleanup()
	t.Cleanup(cleanup)

	dump := &Dump{Site: Site{URL: "https://" + host}, Terms: []Term{
		{Taxonomy: "product_cat", Slug: "tb-bikes", Name: "Bikes", Link: "https://" + host + "/product-category/tb-bikes/"},
		{Taxonomy: "product_cat", Slug: "tb-road", Name: "Road", ParentSlug: "tb-bikes", Link: "https://" + host + "/product-category/tb-bikes/tb-road/"},
		{Taxonomy: "ride_region", Slug: "tb-coast", Name: "Coast", Link: "https://" + host + "/region/tb-coast/"},
	}}
	run := func() *Runner {
		r, err := NewRunner(d, NewStore(pool, "https://"+host), dump, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if r.run, err = r.st.StartRun(ctx, RunRunning, nil); err != nil {
			t.Fatal(err)
		}
		r.state = &SiteState{Mode: ModeEmpty}
		if err := r.importTerms(ctx); err != nil {
			t.Fatal(err)
		}
		if len(r.res.Errors) > 0 || r.res.Terms != 3 {
			t.Fatalf("terms %d, errors %+v", r.res.Terms, r.res.Errors)
		}
		return r
	}
	r := run()
	for old, want := range map[string]string{
		"/product-category/tb-bikes":         "/product-category/tb-bikes",
		"/product-category/tb-bikes/tb-road": "/product-category/tb-bikes/tb-road",
		"/region/tb-coast":                   "/region/tb-coast",
	} {
		if got := normPath(r.termPaths[old]); got != want {
			t.Errorf("%s: new address %q, want %q (no redirect needed)", old, got, want)
		}
	}
	if _, err := d.Taxonomy.GetTermBySlug(ctx, "product-category", "tb-bikes"); err != nil {
		t.Errorf("no product-category term: %v", err)
	}

	// An import made before kept its kind: a re-run must not move it.
	if _, err := pool.Exec(ctx, `UPDATE hatamoto_terms SET kind = 'product_cat' WHERE kind = 'product-category' AND slug LIKE 'tb-%'`); err != nil {
		t.Fatal(err)
	}
	r = run()
	if got := r.termPaths["/product-category/tb-bikes"]; got != taxonomy.ArchivePrefix("product_cat")+"tb-bikes" {
		t.Errorf("a re-run moved the earlier import's terms: %q", got)
	}
}
