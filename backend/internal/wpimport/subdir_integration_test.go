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

// The old home page of a WordPress in /wp/ answered 404 after the import: the
// front page is never redirected, and its old path "/wp" was not "/". It now
// forwards to the home page.
func TestSubdirectoryOldHomeForwards_Integration(t *testing.T) {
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
	if tag, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('sub test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'sub test'`) })
	}
	const host = "sub.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, NewStore(pool, "https://"+host).Ref())
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path = '/wp' OR source_path LIKE '/wp/%'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	dump, err := ParseWXR(strings.NewReader(subdirWXR), WXROptions{})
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
		t.Fatalf("errors: %+v", r.res.Errors)
	}
	got := map[string]string{}
	list, _, err := d.Redirects.ListRedirects(ctx, redirect.RedirectListParams{Search: "/wp", PerPage: 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range list {
		got[x.SourcePath] = x.TargetURL
	}
	if got["/wp"] != "/" {
		t.Errorf("old home /wp redirects to %q, want /; redirects %v", got["/wp"], got)
	}
	if got["/wp/about"] == "" {
		t.Errorf("old page /wp/about has no redirect; redirects %v", got)
	}
}
