//go:build integration

package history

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPruneThemeVersionsAndStart_Integration(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	id := uuid.NewString()[:8]
	name := "tt-prune-" + id
	k, k2 := Kind("tt_prune_"+id), Kind("tt_prune2_"+id) // private kinds: kind has no CHECK

	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_packages WHERE kind = 'theme' AND name = $1`, name)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_history WHERE kind IN ($1, $2)
			OR (kind = 'theme_active' AND snapshot->>'name' = $3)`, string(k), string(k2), name)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_package_versions WHERE name = $1`, name)
	})

	histRow := func(kind, obj, snap, from, to string) {
		mustExec(t, db, `INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from, valid_to)
			VALUES ($1, $2, $3::jsonb, 'insert', now() - $4::interval, CASE WHEN $5 = '' THEN NULL ELSE now() - $5::interval END)`,
			kind, obj, snap, from, to)
	}
	// Closed theme_active states: "a" is pruned, "b" survives.
	histRow("theme_active", "site", `{"name":"`+name+`","sha256":"a"}`, "3 years", "2 years")
	histRow("theme_active", "site", `{"name":"`+name+`","sha256":"b"}`, "2 years", "6 months")
	version := func(sha, age string) {
		mustExec(t, db, `INSERT INTO hatamoto_package_versions (kind, name, sha256, version, data, source, created_at)
			VALUES ('theme', $1, $2, '1', '\x00', 'upload', now() - $3::interval)`, name, sha, age)
	}
	version("a", "3 years") // only referenced by the pruned state
	version("b", "3 years") // referenced by the surviving state
	version("d", "10 days") // unreferenced but younger than the cutoff
	// c is installed; the keep trigger records its version row, which is then aged.
	mustExec(t, db, `INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, source)
		VALUES ('theme', $1, '1', '{}', '\x00', 'c', 'upload')`, name)
	mustExec(t, db, `UPDATE hatamoto_package_versions SET created_at = now() - interval '3 years' WHERE name = $1 AND sha256 = 'c'`, name)
	// The install also recorded a theme_active state; drop it so only the installed row keeps c.
	mustExec(t, db, `DELETE FROM hatamoto_history WHERE kind = 'theme_active' AND snapshot->>'name' = $1 AND snapshot->>'sha256' = 'c'`, name)

	// Private kinds for Start.
	histRow(string(k), "x", `{}`, "3 years", "2 years")
	histRow(string(k), "y", `{}`, "3 years", "")
	histRow(string(k2), "z", `{}`, "6 months", "")

	before := time.Now().AddDate(-1, 0, 0)
	n, err := NewStore(db).Prune(ctx, before)
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if n < 3 {
		t.Errorf("Prune removed %d rows, want at least 3 (a state, x state, version a)", n)
	}

	present := func(sha string) bool {
		var c int
		if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_package_versions WHERE kind = 'theme' AND name = $1 AND sha256 = $2`, name, sha).Scan(&c); err != nil {
			t.Fatal(err)
		}
		return c > 0
	}
	for sha, want := range map[string]bool{"a": false, "b": true, "c": true, "d": true} {
		if got := present(sha); got != want {
			t.Errorf("version %s present = %v, want %v", sha, got, want)
		}
	}

	var yFrom, zFrom time.Time
	if err := db.Pool().QueryRow(ctx, `SELECT valid_from FROM hatamoto_history WHERE kind = $1 AND object_id = 'y'`, string(k)).Scan(&yFrom); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool().QueryRow(ctx, `SELECT valid_from FROM hatamoto_history WHERE kind = $1 AND object_id = 'z'`, string(k2)).Scan(&zFrom); err != nil {
		t.Fatal(err)
	}

	if got, ok, err := NewStore(db).Start(ctx, k); err != nil || !ok || !got.Equal(yFrom) {
		t.Errorf("uncapped Start = %v %v %v, want %v (earliest surviving row)", got, ok, err, yFrom)
	}
	one := 1
	capped := NewStore(db).WithRetention(func(context.Context) (*int, error) { return &one, nil })
	floor := time.Now().UTC().AddDate(-1, 0, 0)
	if got, ok, err := capped.Start(ctx, k); err != nil || !ok || got.Sub(floor).Abs() > time.Minute {
		t.Errorf("capped Start = %v %v %v, want about %v (cap floor)", got, ok, err, floor)
	}
	if got, ok, err := capped.Start(ctx, k2); err != nil || !ok || !got.Equal(zFrom) {
		t.Errorf("capped Start with a later row = %v %v %v, want %v", got, ok, err, zFrom)
	}
	failing := NewStore(db).WithRetention(func(context.Context) (*int, error) { return nil, errors.New("boom") })
	if _, _, err := failing.Start(ctx, k); err == nil {
		t.Error("Start with an unreadable cap returned no error")
	}
}
