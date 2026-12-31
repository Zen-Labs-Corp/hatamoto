//go:build integration

package history

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestThemeLastActive_Integration(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	name := "tt-last-" + uuid.NewString()[:8]
	// Only one open theme_active state may exist: park the current one while the test runs.
	var parked []int64
	rows, err := db.Pool().Query(ctx, `UPDATE hatamoto_history SET valid_to = now() - interval '100 days'
		WHERE kind = 'theme_active' AND valid_to IS NULL RETURNING id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		parked = append(parked, id)
	}
	rows.Close()
	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_history WHERE kind = 'theme_active' AND snapshot->>'name' = $1`, name)
		_, _ = db.Pool().Exec(c, `UPDATE hatamoto_history SET valid_to = NULL WHERE id = ANY($1)`, parked)
	})
	row := func(sha, from, to string) {
		mustExec(t, db, `INSERT INTO hatamoto_history (kind, object_id, snapshot, op, valid_from, valid_to)
			VALUES ('theme_active', 'site', $1::jsonb, 'insert', now() - $2::interval, CASE WHEN $3 = '' THEN NULL ELSE now() - $3::interval END)`,
			`{"name":"`+name+`","sha256":"`+sha+`"}`, from, to)
	}
	row("a", "10 days", "3 days")
	row("a", "2 days", "1 day")
	row("b", "1 day", "")

	s := NewStore(db)
	at, ok, err := s.ThemeLastActive(ctx, name, "a")
	if err != nil || !ok {
		t.Fatalf("ThemeLastActive(a) = %v %v %v, want a time", at, ok, err)
	}
	if d := time.Since(at); d < 23*time.Hour || d > 25*time.Hour {
		t.Errorf("ThemeLastActive(a) ended %v ago, want about 1 day", d)
	}
	for _, sha := range []string{"b", "unknown"} {
		if _, ok, err := s.ThemeLastActive(ctx, name, sha); err != nil || ok {
			t.Errorf("ThemeLastActive(%s) ok=%v err=%v, want not found", sha, ok, err)
		}
	}
}
