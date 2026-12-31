//go:build integration

package history

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
)

func TestTimelineAndAdjacentMenu(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)

	menuID := uuid.New()
	name := "tl-" + uuid.NewString()[:8]
	forgetHistory(t, db, KindMenu, menuID.String())
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, menuID) })

	t0 := mark(t, db)
	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, $2, $2)`, menuID, name)
	t1 := mark(t, db)
	mustExec(t, db, `UPDATE hatamoto_menus SET name = $2 WHERE id = $1`, menuID, name+"-b")
	t2 := mark(t, db)
	mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, menuID)
	t3 := mark(t, db)

	q := TimelineQuery{Kinds: []Kind{KindMenu}, From: t0, To: t3}
	page, err := s.Timeline(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	wantVerbs := []Verb{VerbRemoved, VerbChanged, VerbAdded}
	if len(page.Changes) != 3 || page.Next != nil {
		t.Fatalf("changes %+v next %v", page.Changes, page.Next)
	}
	for i, v := range wantVerbs {
		c := page.Changes[i]
		if c.Verb != v || c.Kind != KindMenu || c.ObjectID != menuID.String() {
			t.Fatalf("change %d: %+v", i, c)
		}
	}
	if got := page.Changes[1].Label; got != name+"-b" {
		t.Fatalf("label %q", got)
	}

	if other, err := s.Timeline(ctx, TimelineQuery{Kinds: []Kind{KindRedirect}, From: t0, To: t3}); err != nil || len(other.Changes) != 0 {
		t.Fatalf("kind filter: %+v %v", other, err)
	}

	var seen []Verb
	q.Limit = 1
	for range 5 {
		p, err := s.Timeline(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range p.Changes {
			seen = append(seen, c.Verb)
		}
		if p.Next == nil {
			break
		}
		q.Before = p.Next
	}
	if len(seen) != 3 || seen[0] != VerbRemoved || seen[2] != VerbAdded {
		t.Fatalf("paging saw %v", seen)
	}

	prev, next, err := s.Adjacent(ctx, t2)
	if err != nil {
		t.Fatal(err)
	}
	if prev == nil || next == nil || prev.Before(t0) || !prev.Before(t1) || !next.After(t2) || next.After(t3) {
		t.Fatalf("adjacent: prev %v next %v (t1 %v t2 %v t3 %v)", prev, next, t1, t2, t3)
	}

	// Before the first recorded change there is no previous stop.
	var first time.Time
	if err := db.Pool().QueryRow(ctx, `SELECT coalesce(min(valid_from), now()) FROM hatamoto_history WHERE op <> 'baseline'`).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if prev, _, err := s.Adjacent(ctx, first); err != nil || prev != nil {
		t.Fatalf("prev before first change: %v %v", prev, err)
	}
}

// A save that touches several objects in one transaction is one step, however many
// instants it wrote.
func TestAdjacentStepsWholeTransactions(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)

	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for _, id := range ids {
		forgetHistory(t, db, KindMenu, id.String())
	}
	t.Cleanup(func() {
		for _, id := range ids {
			mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, id)
		}
	})
	save := func(q string) {
		t.Helper()
		tx, err := db.Pool().Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range ids {
			if _, err := tx.Exec(ctx, q, id, "ms-"+id.String()[:8]); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	span := func(from, to time.Time) (lo, hi time.Time) {
		t.Helper()
		if err := db.Pool().QueryRow(ctx, `SELECT min(valid_from), max(valid_from) FROM hatamoto_history
			WHERE kind = 'menu' AND op <> 'baseline' AND valid_from > $1 AND valid_from < $3 AND object_id = ANY($2)`,
			from, []string{ids[0].String(), ids[1].String(), ids[2].String()}, to).Scan(&lo, &hi); err != nil {
			t.Fatal(err)
		}
		return lo, hi
	}

	t0 := mark(t, db)
	save(`INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, $2, $2)`)
	t1 := mark(t, db)
	save(`UPDATE hatamoto_menus SET name = name || '-b' WHERE id = $1 AND $2 <> ''`)
	t2 := mark(t, db)
	save(`UPDATE hatamoto_menus SET name = name || '-c' WHERE id = $1 AND $2 <> ''`)
	t3 := mark(t, db)
	lo1, hi1 := span(t0, t1)
	lo2, hi2 := span(t1, t2)
	lo3, hi3 := span(t2, t3)
	if !lo1.Before(hi1) || !lo2.Before(hi2) || !lo3.Before(hi3) {
		t.Fatalf("each save should write several instants: %v-%v %v-%v %v-%v", lo1, hi1, lo2, hi2, lo3, hi3)
	}

	// From the end of the last save, Previous is the end of the middle save, not a write inside the last.
	prev, _, err := s.Adjacent(ctx, hi3)
	if err != nil || prev == nil || !prev.Equal(hi2) {
		t.Fatalf("prev from the last save: %v (want %v) %v", prev, hi2, err)
	}
	// From the middle of the middle save, Next is the end of the last save.
	_, next, err := s.Adjacent(ctx, lo2)
	if err != nil || next == nil || !next.Equal(hi3) {
		t.Fatalf("next from the middle save: %v (want %v) %v", next, hi3, err)
	}
	// From a date between saves, Previous skips the save already on screen.
	prev, _, err = s.Adjacent(ctx, t2)
	if err != nil || prev == nil || !prev.Equal(hi1) {
		t.Fatalf("prev from between saves: %v (want %v) %v", prev, hi1, err)
	}
}

// ownMenus gives a test two fresh menus (history forgotten, rows removed on cleanup) and a
// helper that runs one statement per menu in a single transaction.
func ownMenus(t *testing.T, db *database.DB) (ids []uuid.UUID, inTx func(q string, args ...uuid.UUID)) {
	t.Helper()
	ctx := context.Background()
	ids = []uuid.UUID{uuid.New(), uuid.New()}
	for _, id := range ids {
		forgetHistory(t, db, KindMenu, id.String())
	}
	t.Cleanup(func() {
		for _, id := range ids {
			mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, id)
		}
	})
	return ids, func(q string, args ...uuid.UUID) {
		t.Helper()
		tx, err := db.Pool().Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range args {
			if _, err := tx.Exec(ctx, q, id, "md-"+id.String()[:8]); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func idStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

// deleteTwoMenus inserts two menus, deletes both in one transaction and returns the last
// insert instant and the two removal instants.
func deleteTwoMenus(t *testing.T, db *database.DB) (ids []uuid.UUID, insHi, lo, hi, t2 time.Time) {
	t.Helper()
	ctx := context.Background()
	ids, inTx := ownMenus(t, db)
	inTx(`INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, $2, $2)`, ids...)
	t1 := mark(t, db)
	inTx(`DELETE FROM hatamoto_menus WHERE id = $1 AND $2 <> ''`, ids...)
	t2 = mark(t, db)
	var distinct int
	var allSet bool
	if err := db.Pool().QueryRow(ctx, `SELECT min(valid_to), max(valid_to), count(DISTINCT ended_txid), bool_and(ended_txid IS NOT NULL)
		FROM hatamoto_history WHERE kind = 'menu' AND object_id = ANY($1) AND valid_to > $2`,
		idStrings(ids), t1).Scan(&lo, &hi, &distinct, &allSet); err != nil {
		t.Fatal(err)
	}
	if !lo.Before(hi) || distinct != 1 || !allSet {
		t.Fatalf("delete should write two instants of one transaction: %v %v txids=%d set=%v", lo, hi, distinct, allSet)
	}
	if err := db.Pool().QueryRow(ctx, `SELECT max(valid_from) FROM hatamoto_history
		WHERE kind = 'menu' AND op = 'insert' AND object_id = ANY($1)`, idStrings(ids)).Scan(&insHi); err != nil {
		t.Fatal(err)
	}
	return ids, insHi, lo, hi, t2
}

// A delete of several objects in one transaction is one step, however many instants it wrote.
func TestAdjacentGroupsDeletesByTransaction(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)
	_, insHi, _, hi, t2 := deleteTwoMenus(t, db)

	prev, _, err := s.Adjacent(ctx, hi)
	if err != nil || prev == nil || !prev.Equal(insHi) {
		t.Fatalf("prev from the end of the delete: %v (want %v) %v", prev, insHi, err)
	}
	_, next, err := s.Adjacent(ctx, insHi)
	if err != nil || next == nil || !next.Equal(hi) {
		t.Fatalf("next from the inserts: %v (want %v) %v", next, hi, err)
	}
	prev, _, err = s.Adjacent(ctx, t2)
	if err != nil || prev == nil || !prev.Equal(insHi) {
		t.Fatalf("prev from after the delete: %v (want %v) %v", prev, insHi, err)
	}
}

// A save that removes one object and adds another is one step.
func TestAdjacentDeleteAndInsertInOneTransaction(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)
	ids, inTx := ownMenus(t, db)
	a, b := ids[0], ids[1]

	inTx(`INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, $2, $2)`, a)
	mark(t, db)
	var insA time.Time
	if err := db.Pool().QueryRow(ctx, `SELECT valid_from FROM hatamoto_history WHERE kind = 'menu' AND object_id = $1`, a.String()).Scan(&insA); err != nil {
		t.Fatal(err)
	}
	// One transaction: delete A, add B.
	tx, err := db.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM hatamoto_menus WHERE id = $1`, a); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, $2, $2)`, b, "md-"+b.String()[:8]); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var end time.Time
	if err := db.Pool().QueryRow(ctx, `SELECT greatest(
		(SELECT valid_to FROM hatamoto_history WHERE kind = 'menu' AND object_id = $1),
		(SELECT valid_from FROM hatamoto_history WHERE kind = 'menu' AND object_id = $2))`, a.String(), b.String()).Scan(&end); err != nil {
		t.Fatal(err)
	}

	prev, _, err := s.Adjacent(ctx, end)
	if err != nil || prev == nil || !prev.Equal(insA) {
		t.Fatalf("prev from the end of the save: %v (want %v) %v", prev, insA, err)
	}
	_, next, err := s.Adjacent(ctx, insA)
	if err != nil || next == nil || !next.Equal(end) {
		t.Fatalf("next from before the save: %v (want %v) %v", next, end, err)
	}
}

// Removals recorded before ended_txid existed stand alone, as before.
func TestAdjacentLegacyRemovalsStandAlone(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)
	ids, _, lo, hi, _ := deleteTwoMenus(t, db)

	mustExec(t, db, `UPDATE hatamoto_history SET ended_txid = NULL WHERE kind = 'menu' AND object_id = ANY($1)`, idStrings(ids))
	prev, _, err := s.Adjacent(ctx, hi)
	if err != nil || prev == nil || !prev.Equal(lo) {
		t.Fatalf("legacy prev from the later removal: %v (want %v) %v", prev, lo, err)
	}
}

func TestTimelineObjectFiltersOneTerm(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)

	a, b := uuid.New(), uuid.New()
	pre := uuid.NewString()[:8]
	forgetHistory(t, db, KindTerm, a.String())
	forgetHistory(t, db, KindTerm, b.String())
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_terms WHERE id = ANY($1)`, []uuid.UUID{a, b}) })

	t0 := mark(t, db)
	mustExec(t, db, `INSERT INTO hatamoto_terms (id, kind, slug, name) VALUES ($1, 'tag', $2, 'A')`, a, "a-"+pre)
	mustExec(t, db, `INSERT INTO hatamoto_terms (id, kind, slug, name) VALUES ($1, 'tag', $2, 'B')`, b, "b-"+pre)
	mark(t, db)
	mustExec(t, db, `UPDATE hatamoto_terms SET name = 'A2' WHERE id = $1`, a)
	t1 := mark(t, db)

	page, err := s.Timeline(ctx, TimelineQuery{Kinds: []Kind{KindTerm}, Object: a.String(), From: t0, To: t1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Changes) != 2 {
		t.Fatalf("want 2 changes for term a, got %+v", page.Changes)
	}
	for _, c := range page.Changes {
		if c.ObjectID != a.String() || c.Parent != "" {
			t.Fatalf("unexpected change %+v", c)
		}
	}
}

func TestTimelineParentOnMenuItems(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)

	m1, m2, i1, i2 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	pre := uuid.NewString()[:8]
	forgetHistory(t, db, KindMenu, m1.String())
	forgetHistory(t, db, KindMenu, m2.String())
	forgetHistory(t, db, KindMenuItem, i1.String())
	forgetHistory(t, db, KindMenuItem, i2.String())
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = ANY($1)`, []uuid.UUID{m1, m2}) })
	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, 'one', $2), ($3, 'two', $4)`, m1, "m1-"+pre, m2, "m2-"+pre)

	t0 := mark(t, db)
	// Back to back, same transaction clock: two menus must not fold into one change.
	mustExec(t, db, `INSERT INTO hatamoto_menu_items (id, menu_id, label, link_type, url) VALUES ($1, $2, 'x', 'external', '/x')`, i1, m1)
	mustExec(t, db, `INSERT INTO hatamoto_menu_items (id, menu_id, label, link_type, url) VALUES ($1, $2, 'y', 'external', '/y')`, i2, m2)
	t1 := mark(t, db)

	all, err := s.Timeline(ctx, TimelineQuery{Kinds: []Kind{KindMenuItem}, From: t0, To: t1})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Changes) != 2 {
		t.Fatalf("items of two menus folded: %+v", all.Changes)
	}

	page, err := s.Timeline(ctx, TimelineQuery{Kinds: []Kind{KindMenu, KindMenuItem}, Object: m1.String(), From: t0, To: t1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Changes) != 1 || page.Changes[0].Kind != KindMenuItem || page.Changes[0].Parent != m1.String() {
		t.Fatalf("menu filter: %+v", page.Changes)
	}

	mustExec(t, db, `DELETE FROM hatamoto_menu_items WHERE id = $1`, i1)
	t2 := mark(t, db)
	rm, err := s.Timeline(ctx, TimelineQuery{Kinds: []Kind{KindMenuItem}, Object: m1.String(), From: t1, To: t2})
	if err != nil {
		t.Fatal(err)
	}
	if len(rm.Changes) != 1 || rm.Changes[0].Verb != VerbRemoved || rm.Changes[0].Parent != m1.String() {
		t.Fatalf("removal parent: %+v", rm.Changes)
	}
}
