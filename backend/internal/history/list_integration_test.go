//go:build integration

package history

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestList(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)

	menuID := uuid.New()
	name := "ls-" + uuid.NewString()[:8]
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, menuID) })
	forgetHistory(t, db, KindMenu, menuID.String())

	t0 := mark(t, db)
	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, $2, $2)`, menuID, name)
	t1 := mark(t, db)
	mustExec(t, db, `UPDATE hatamoto_menus SET name = $2 WHERE id = $1`, menuID, name+"-b")
	t2 := mark(t, db)
	mustExec(t, db, `UPDATE hatamoto_menus SET name = $2 WHERE id = $1`, menuID, name+"-c")
	t3 := mark(t, db)

	q := ListQuery{Kind: KindMenu, ObjectID: menuID.String()}
	page, err := s.List(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Versions) != 3 || page.Next != "" {
		t.Fatalf("page = %+v", page)
	}
	for i, op := range []string{"update", "update", "insert"} {
		v := page.Versions[i]
		if v.Op != op || v.Kind != KindMenu || string(v.Snapshot) != "null" {
			t.Errorf("version %d = %+v", i, v)
		}
	}
	if page.Versions[0].ValidTo != nil || page.Versions[2].ValidTo == nil {
		t.Errorf("valid_to: newest %v, oldest %v", page.Versions[0].ValidTo, page.Versions[2].ValidTo)
	}

	// Walk one row at a time.
	var ids []int64
	q.Limit = 1
	for range 5 {
		p, err := s.List(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range p.Versions {
			ids = append(ids, v.ID)
		}
		if p.Next == "" {
			break
		}
		q.Cursor = p.Next
	}
	if len(ids) != 3 || ids[0] != page.Versions[0].ID || ids[2] != page.Versions[2].ID {
		t.Errorf("paged ids = %v", ids)
	}

	// From/To select on valid_from: [t1, t3) holds the two updates... and not the insert.
	win, err := s.List(ctx, ListQuery{Kind: KindMenu, ObjectID: menuID.String(), From: t1, To: t3})
	if err != nil || len(win.Versions) != 2 {
		t.Fatalf("window = %+v, %v", win, err)
	}
	win, err = s.List(ctx, ListQuery{Kind: KindMenu, ObjectID: menuID.String(), From: t0, To: t2})
	if err != nil || len(win.Versions) != 2 || win.Versions[0].Op != "update" {
		t.Errorf("window [t0,t2) = %+v, %v", win, err)
	}

	none, err := s.List(ctx, ListQuery{Kind: KindMenu, ObjectID: uuid.NewString()})
	if err != nil || len(none.Versions) != 0 {
		t.Errorf("other object = %+v, %v", none, err)
	}
	if _, err := s.List(ctx, ListQuery{Kind: KindMenu, Cursor: "bad"}); err == nil {
		t.Error("bad cursor accepted")
	}
}

func TestListKindsAndFloor(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	s := NewStore(db)

	menuID := uuid.New()
	name := "lk-" + uuid.NewString()[:8]
	t.Cleanup(func() { mustExec(t, db, `DELETE FROM hatamoto_menus WHERE id = $1`, menuID) })
	forgetHistory(t, db, KindMenu, menuID.String())

	t0 := mark(t, db)
	mustExec(t, db, `INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, $2, $2)`, menuID, name)
	mark(t, db)
	mustExec(t, db, `UPDATE hatamoto_menus SET name = $2 WHERE id = $1`, menuID, name+"-b")
	t2 := mark(t, db)
	mustExec(t, db, `UPDATE hatamoto_menus SET name = $2 WHERE id = $1`, menuID, name+"-c")
	mark(t, db)

	own := func(p ListPage) int {
		n := 0
		for _, v := range p.Versions {
			if v.Kind == KindMenu && v.ObjectID == menuID.String() {
				n++
			}
		}
		return n
	}

	page, err := s.List(ctx, ListQuery{Kinds: []Kind{KindTerm}, From: t0, Limit: 200})
	if err != nil || own(page) != 0 {
		t.Errorf("term kinds = %d menu rows, %v", own(page), err)
	}
	for _, v := range page.Versions {
		if v.Kind != KindTerm {
			t.Errorf("kinds [term] returned a %s row", v.Kind)
		}
	}
	page, err = s.List(ctx, ListQuery{Kinds: []Kind{KindMenu}, From: t0, Limit: 200})
	if err != nil || own(page) != 3 {
		t.Errorf("menu kinds = %d menu rows, %v; want 3", own(page), err)
	}

	page, err = s.List(ctx, ListQuery{Kinds: []Kind{}})
	if err != nil || len(page.Versions) != 0 || page.Next != "" {
		t.Errorf("empty kinds = %+v, %v", page, err)
	}

	// The insert state ended before t2 (what Prune(t2) deletes); the update that ended after t2
	// and the current state stay.
	page, err = s.List(ctx, ListQuery{Kind: KindMenu, ObjectID: menuID.String(), Floor: t2})
	if err != nil || len(page.Versions) != 2 {
		t.Fatalf("floor t2 = %+v, %v", page, err)
	}
	if page.Versions[0].ValidTo != nil || page.Versions[1].Op != "update" {
		t.Errorf("floor t2 versions = %+v", page.Versions)
	}

	if _, err := s.List(ctx, ListQuery{Kinds: []Kind{"nope"}}); !errors.Is(err, ErrUnknownKind) {
		t.Errorf("unknown kind err = %v", err)
	}
}
