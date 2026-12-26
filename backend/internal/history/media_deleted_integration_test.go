//go:build integration

package history

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
)

func TestDeletedMedia(t *testing.T) {
	db := newHistoryDB(t)
	s := NewStore(db)
	ctx := context.Background()

	tag := uuid.NewString()
	pathA := "dm/" + tag + "-a.png"
	varA := "dm/" + tag + "-a_large.png"
	pathB := "dm/" + tag + "-b.png"
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	t.Cleanup(func() {
		ids := []uuid.UUID{a, b, c}
		mustExec(t, db, `DELETE FROM hatamoto_media WHERE id = ANY($1)`, ids)
		mustExec(t, db, `DELETE FROM hatamoto_history WHERE kind = 'media_meta' AND object_id = ANY($1)`,
			[]string{a.String(), b.String(), c.String()})
	})

	insert := func(id uuid.UUID, path, variants string) {
		mustExec(t, db, `INSERT INTO hatamoto_media (id, filename, original_filename, mime_type, file_size, storage_path, variants)
			VALUES ($1, 'f.png', 'f.png', 'image/png', 1, $2, $3::jsonb)`, id, path, variants)
	}
	insert(a, pathA, `[{"size":"large","path":"`+varA+`"}]`)
	insert(b, pathB, `[]`)
	mustExec(t, db, `DELETE FROM hatamoto_media WHERE id = $1`, a)

	got := map[string]DeletedMediaPath{}
	list := func() {
		t.Helper()
		out, err := s.DeletedMedia(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got = map[string]DeletedMediaPath{}
		for _, d := range out {
			got[d.Path] = d
		}
	}
	list()
	orig, ok := got[pathA]
	if !ok || !orig.Original || !orig.From.Before(orig.To) {
		t.Fatalf("original of deleted item = %+v, found %v", orig, ok)
	}
	if v, ok := got[varA]; !ok || v.Original || !v.From.Before(v.To) {
		t.Fatalf("variant of deleted item = %+v, found %v", v, ok)
	}
	if l, ok := got[pathB]; !ok || !l.Live {
		t.Fatalf("a live item's path = %+v, found %v; want a Live entry", l, ok)
	}
	if orig.Live || got[varA].Live {
		t.Fatal("a deleted item's path is flagged Live")
	}

	insert(c, pathA, `[]`) // a live row owns the path again: it wins
	list()
	if l, ok := got[pathA]; !ok || !l.Live {
		t.Fatalf("a path owned by a live row = %+v, found %v; want a Live entry", l, ok)
	}
	if _, ok := got[varA]; !ok {
		t.Fatal("the unowned variant path disappeared")
	}
}

func TestDeletedMedia_OneMediaScan(t *testing.T) {
	db := newHistoryDB(t)
	ctx := database.WithSuperadmin(context.Background())
	conn, err := db.GetConn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	var plan string
	if err := conn.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+deletedMediaSQL).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(plan, `"Relation Name": "hatamoto_media"`); n != 1 {
		t.Fatalf("hatamoto_media scanned %d times, want 1:\n%s", n, plan)
	}
}
