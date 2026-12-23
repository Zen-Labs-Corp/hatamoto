//go:build integration

package wpimport

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// A subsite imported while exports were read under the network's address keeps
// that key; a subsite with no such import, or another site of the network, does not.
func TestAdoptLegacyKey_Integration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	const network, sub = "https://www.legacykey.example.test", "https://sub.legacykey.example.test"
	refs := []string{NewStore(pool, network).Ref(), NewStore(pool, sub).Ref()}
	cleanup := func() { _, _ = pool.Exec(ctx, `DELETE FROM hatamoto_import_runs WHERE source_ref = ANY($1)`, refs) }
	cleanup()
	t.Cleanup(cleanup)
	addRun := func(t *testing.T, siteURL, report string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO hatamoto_import_runs (source, source_ref, status, options, report) VALUES ($1, $2, 'completed', '{}', $3)`,
			SourceName, NewStore(pool, siteURL).Ref(), report); err != nil {
			t.Fatal(err)
		}
	}
	dump := func() *Dump { return &Dump{Site: Site{URL: sub, NetworkURL: network, Title: "Sub shop"}} }
	adopt := func(t *testing.T) string {
		t.Helper()
		d := dump()
		if err := AdoptLegacyKey(ctx, pool, d); err != nil {
			t.Fatal(err)
		}
		return d.Site.Key()
	}

	if got := adopt(t); got != sub {
		t.Errorf("no earlier import: key %q, want the subsite's own %q", got, sub)
	}
	addRun(t, network, `{"report": {"site": {"Title": "Main site"}}}`)
	if got := adopt(t); got != sub {
		t.Errorf("the network's main site was imported: key %q, want %q", got, sub)
	}
	addRun(t, network, `{"report": {"site": {"Title": "Sub shop"}}}`)
	if got := adopt(t); got != network {
		t.Errorf("the subsite was imported under the network address: key %q, want %q", got, network)
	}
	addRun(t, sub, `{"site": {"Title": "Sub shop"}}`)
	if got := adopt(t); got != sub {
		t.Errorf("the subsite has runs of its own: key %q, want %q", got, sub)
	}
}
