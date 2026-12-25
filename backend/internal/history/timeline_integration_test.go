//go:build integration

package history

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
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
	if prev == nil || next == nil || prev.Before(t1) || !prev.Before(t2) || !next.After(t2) || next.After(t3) {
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
