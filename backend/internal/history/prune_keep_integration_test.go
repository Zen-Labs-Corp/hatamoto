//go:build integration

package history

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPruneKeepsLastThreeThemeVersions_Integration(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	id := uuid.NewString()[:8]
	big, small, tie := "tt-keep-big-"+id, "tt-keep-small-"+id, "tt-keep-tie-"+id

	t.Cleanup(func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_package_versions WHERE name = ANY($1)`, []string{big, small, tie})
	})
	version := func(name, sha string, years int) {
		mustExec(t, db, `INSERT INTO hatamoto_package_versions (kind, name, sha256, version, data, source, created_at)
			VALUES ('theme', $1, $2, '1', '\x00', 'upload', now() - $3::int * interval '1 year')`, name, sha, years)
	}
	for i, sha := range []string{"v5", "v4", "v3", "v2", "v1"} {
		version(big, sha, 5-i)
	}
	version(small, "s2", 4)
	version(small, "s1", 3)
	// Four versions with the same created_at: the higher sha256 values stay.
	for _, sha := range []string{"t1", "t2", "t3", "t4"} {
		version(tie, sha, 2)
	}
	mustExec(t, db, `UPDATE hatamoto_package_versions SET created_at = (SELECT min(created_at) FROM hatamoto_package_versions WHERE name = $1) WHERE name = $1`, tie)

	if _, err := NewStore(db).Prune(ctx, time.Now().AddDate(0, -6, 0)); err != nil {
		t.Fatalf("Prune: %v", err)
	}

	kept := func(name string) []string {
		rows, err := db.Pool().Query(ctx, `SELECT sha256 FROM hatamoto_package_versions WHERE kind = 'theme' AND name = $1`, name)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		sort.Strings(out)
		return out
	}
	for name, want := range map[string]string{big: "v1 v2 v3", small: "s1 s2", tie: "t2 t3 t4"} {
		got := ""
		for i, s := range kept(name) {
			if i > 0 {
				got += " "
			}
			got += s
		}
		if got != want {
			t.Errorf("%s kept %q, want %q", name, got, want)
		}
	}
}
