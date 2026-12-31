//go:build integration

package wpimport

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
)

// A first import ledgers every entry it created; a re-sync with one changed
// post ledgers exactly that post as changed, with the version before.
func TestLedgerEntities_Integration(t *testing.T) {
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
	if tag, err := pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('wp ledger test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	} else if tag.RowsAffected() == 1 {
		t.Cleanup(func() {
			_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_site_config WHERE company_name = 'wp ledger test'`)
		})
	}

	const host = "ledger-entities.example.test"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_runs WHERE source_ref LIKE '%`+host+`'`)
		_, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_map WHERE source = $1`, SourceName+":https://"+host)
	}
	cleanup()
	t.Cleanup(cleanup)

	raw, err := os.ReadFile("testdata/plain-blog.wxr.xml")
	if err != nil {
		t.Fatal(err)
	}
	store := NewStore(pool, "https://"+host)
	run := func(wxr string) *Runner {
		t.Helper()
		dump, err := ParseWXR(strings.NewReader(strings.ReplaceAll(wxr, "old.example.test", host)), WXROptions{})
		if err != nil {
			t.Fatal(err)
		}
		r, err := NewRunner(d, store, dump, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if r.run, err = store.StartRun(ctx, RunRunning, nil); err != nil {
			t.Fatal(err)
		}
		r.state = &SiteState{Mode: ModeExisting}
		for _, step := range []func(context.Context) error{r.prepareSchemas, r.importContentAndComments} {
			if err := step(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if r.res.Failed != 0 || len(r.res.Errors) > 0 {
			t.Fatalf("failed=%d errors=%+v", r.res.Failed, r.res.Errors)
		}
		return r
	}
	ledgerOf := func(r *Runner) map[string]string {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT target, action || ':' || COALESCE(before_version::text, '') FROM hatamoto_import_ledger WHERE run_id = $1 AND kind = 'entity'`, r.run.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		got := map[string]string{}
		for rows.Next() {
			var target, v string
			if err := rows.Scan(&target, &v); err != nil {
				t.Fatal(err)
			}
			got[target] = v
		}
		return got
	}

	r1 := run(string(raw))
	got := ledgerOf(r1)
	if len(got) != r1.res.Created || r1.res.Created != 3 {
		t.Fatalf("first run: %d ledger rows, %d created, want 3 each", len(got), r1.res.Created)
	}
	for target, v := range got {
		if v != "created:" {
			t.Errorf("first run: %s = %q, want created", target, v)
		}
	}

	versions := func() map[string]int {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT id::text, version FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'wp:`+host+`:%'`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]int{}
		for rows.Next() {
			var id string
			var v int
			if err := rows.Scan(&id, &v); err != nil {
				t.Fatal(err)
			}
			out[id] = v
		}
		return out
	}
	before := versions()
	r2 := run(strings.Replace(string(raw), "Hello from the sample blog.", "Hello again from the sample blog.", 1))
	got = ledgerOf(r2)
	// A re-sync rewrites every item it reads, so each is ledgered as changed with
	// the version it had before this run; only the edited post gained a version.
	if len(got) != 3 {
		t.Fatalf("re-sync: ledger %v, want 3 changed rows", got)
	}
	after := versions()
	bumped := 0
	for target, v := range got {
		if want := "changed:" + strconv.Itoa(before[target]); v != want {
			t.Errorf("re-sync: %s = %q, want %q", target, v, want)
		}
		if after[target] == before[target]+1 {
			bumped++
		}
	}
	if bumped != 1 {
		t.Errorf("%d entries gained a version, want 1 (the edited post)", bumped)
	}
}
