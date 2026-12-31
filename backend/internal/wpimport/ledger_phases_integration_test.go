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
)

// Terms, menus and redirects a run writes are ledgered with the action that
// ran: a first run creates them, a re-sync changes the menu and the rule.
func TestLedgerPhases_Integration(t *testing.T) {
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
	if tag, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wp ledger phases') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() {
			_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'wp ledger phases'`)
		})
	}

	const host, slug = "https://wplph.example.test", "wplph-menu"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_menus WHERE slug = $1`, slug)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_terms WHERE slug LIKE 'wplph-%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/wplph-%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_runs WHERE source_ref LIKE '%wplph.example.test'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, SourceName+":"+host)
	}
	cleanup()
	t.Cleanup(cleanup)

	store := NewStore(pool, host)
	run := func(second string) *Runner {
		t.Helper()
		dump := &Dump{Site: Site{URL: host},
			Terms: []Term{{ID: "5", Taxonomy: "category", Slug: "wplph-news", Name: "Wplph News"}},
			Menus: []Menu{{ID: "7", Name: "Wplph", Slug: slug, Items: []MenuItem{
				{ID: "1", Title: "Home", URL: "/", Type: "custom"},
				{ID: "2", Title: second, URL: "https://other.example.test/", Type: "custom"},
			}}}}
		file := &RedirectsFile{Rules: []RedirectRule{{Source: "/wplph-old", Target: "/wplph-new-" + second, Code: 301, Enabled: true, Origin: OriginRedirection}}}
		r, err := NewRunner(d, store, dump, Options{RedirectsFile: file})
		if err != nil {
			t.Fatal(err)
		}
		if r.run, err = store.StartRun(ctx, RunRunning, nil); err != nil {
			t.Fatal(err)
		}
		r.state = &SiteState{Mode: ModeExisting}
		for _, step := range []func(context.Context) error{r.prepareSchemas, r.importTerms, r.prepareRedirectRules, r.importMenus, r.importRedirectRules} {
			if err := step(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.upsertRedirect(ctx, "/wplph-legacy", "/wplph-new-"+second); err != nil {
			t.Fatal(err)
		}
		if len(r.res.Errors) > 0 {
			t.Fatalf("errors: %+v", r.res.Errors)
		}
		return r
	}
	ledger := func(r *Runner) map[LedgerKind][]string {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT kind, action FROM hatamoto_import_ledger WHERE run_id = $1 ORDER BY seq`, r.run.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		got := map[LedgerKind][]string{}
		for rows.Next() {
			var kind, action string
			if err := rows.Scan(&kind, &action); err != nil {
				t.Fatal(err)
			}
			got[LedgerKind(kind)] = append(got[LedgerKind(kind)], action)
		}
		return got
	}
	check := func(label string, got map[LedgerKind][]string, kind LedgerKind, want ...string) {
		t.Helper()
		if len(got[kind]) != len(want) {
			t.Errorf("%s: %s ledger %v, want %v", label, kind, got[kind], want)
			return
		}
		for i := range want {
			if got[kind][i] != want[i] {
				t.Errorf("%s: %s ledger %v, want %v", label, kind, got[kind], want)
				return
			}
		}
	}

	got := ledger(run("a"))
	check("first run", got, LedgerTerm, ActionCreated)
	check("first run", got, LedgerMenu, ActionCreated)
	check("first run", got, LedgerRedirect, ActionCreated, ActionCreated)

	got = ledger(run("b"))
	check("re-sync", got, LedgerTerm, ActionChanged)
	check("re-sync", got, LedgerMenu, ActionChanged)
	check("re-sync", got, LedgerRedirect, ActionChanged, ActionChanged)
}
