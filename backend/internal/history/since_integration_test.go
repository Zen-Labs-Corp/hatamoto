//go:build integration

package history

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
)

// asUser runs one write stamped as user, so the history row records the actor.
func asUser(t *testing.T, db *database.DB, user uuid.UUID, q string, args ...any) {
	t.Helper()
	if _, err := database.ExecAs(database.WithUser(context.Background(), user), db.Pool(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func TestSinceReturnsEditsAndRemovals(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)

	menuID, item1, item2 := uuid.New(), uuid.New(), uuid.New()
	pre := uuid.NewString()[:8]
	forgetHistory(t, db, KindMenu, menuID.String())
	forgetHistory(t, db, KindMenuItem, item1.String())
	forgetHistory(t, db, KindMenuItem, item2.String())
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, menuID) })
	userA, userB := uuid.New(), uuid.New()

	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, 'one', $2)`, menuID, "s-"+pre)
	mustExec(t, db, `INSERT INTO hatamoto_menu_items (id, menu_id, label, link_type, url) VALUES ($1, $2, 'keep', 'external', '/k')`, item1, menuID)
	mustExec(t, db, `UPDATE hatamoto_menus SET name = 'before' WHERE id = $1`, menuID)
	at := mark(t, db)

	asUser(t, db, userA, `UPDATE hatamoto_menus SET name = 'after' WHERE id = $1`, menuID)
	asUser(t, db, userB, `DELETE FROM hatamoto_menu_items WHERE id = $1`, item1)
	mustExec(t, db, `INSERT INTO hatamoto_menu_items (id, menu_id, label, link_type, url) VALUES ($1, $2, 'late', 'external', '/l')`, item2, menuID)

	own, err := s.Since(ctx, KindMenu, menuID.String(), at, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(own) != 1 || own[0].Removed || own[0].Actor == nil || *own[0].Actor != userA || field(t, &own[0].Version, "name") != "after" {
		t.Fatalf("menu only: %+v", own)
	}

	all, err := s.Since(ctx, KindMenu, menuID.String(), at, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("menu with items: want 3 edits, got %d: %+v", len(all), all)
	}
	var removed *Edit
	for i := range all {
		if all[i].Removed {
			removed = &all[i]
		}
	}
	if removed == nil || removed.Kind != KindMenuItem || removed.ObjectID != item1.String() ||
		removed.Actor == nil || *removed.Actor != userB || !removed.At.Equal(*removed.ValidTo) {
		t.Fatalf("removal: %+v", removed)
	}

	early, err := s.Since(ctx, KindMenu, menuID.String(), mark(t, db), true)
	if err != nil || len(early) != 0 {
		t.Fatalf("nothing after the last mark: %+v %v", early, err)
	}
}

func TestChildrenAsOfKeepsDeletedLeavesLate(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)

	menuID, item1, item2 := uuid.New(), uuid.New(), uuid.New()
	forgetHistory(t, db, KindMenu, menuID.String())
	forgetHistory(t, db, KindMenuItem, item1.String())
	forgetHistory(t, db, KindMenuItem, item2.String())
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, menuID) })

	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, 'one', $2)`, menuID, "c-"+uuid.NewString()[:8])
	mustExec(t, db, `INSERT INTO hatamoto_menu_items (id, menu_id, label, link_type, url) VALUES ($1, $2, 'gone-later', 'external', '/g')`, item1, menuID)
	at := mark(t, db)
	mustExec(t, db, `DELETE FROM hatamoto_menu_items WHERE id = $1`, item1)
	mustExec(t, db, `INSERT INTO hatamoto_menu_items (id, menu_id, label, link_type, url) VALUES ($1, $2, 'added-later', 'external', '/a')`, item2, menuID)

	got, err := s.ChildrenAsOf(ctx, menuID.String(), at)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ObjectID != item1.String() || field(t, &got[0], "label") != "gone-later" {
		t.Fatalf("children as of: %+v", got)
	}
}
