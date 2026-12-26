//go:build integration

package history

import (
	"context"
	"testing"

	"github.com/google/uuid"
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
	if _, ok := got[pathB]; ok {
		t.Fatal("a live item's path is listed as deleted")
	}

	insert(c, pathA, `[]`) // a live row owns the path again: it wins
	list()
	if _, ok := got[pathA]; ok {
		t.Fatal("a path owned by a live row is still listed as deleted")
	}
	if _, ok := got[varA]; !ok {
		t.Fatal("the unowned variant path disappeared")
	}
}
