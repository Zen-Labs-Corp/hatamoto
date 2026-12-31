package historyrestore

import (
	"encoding/json/jsontext"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/history"
)

func edit(id int64, kind history.Kind, object string, actor *uuid.UUID, snap string) history.Edit {
	return history.Edit{
		Version: history.Version{ID: id, Kind: kind, ObjectID: object, Snapshot: jsontext.Value(snap)},
		Actor:   actor,
		At:      time.Unix(1000+id, 0),
	}
}

func TestRestorable(t *testing.T) {
	for _, k := range history.Kinds() {
		want := k != history.KindThemeActive && k != history.KindEntityPublished
		if got := Restorable(k); got != want {
			t.Errorf("Restorable(%s) = %v, want %v", k, got, want)
		}
	}
}

func TestBasis(t *testing.T) {
	a := Item{Key: "a", Token: "1"}
	b := Item{Key: "b", Token: "2"}
	if basis([]Item{a, b}, 7) != basis([]Item{b, a}, 7) {
		t.Error("the basis depends on item order")
	}
	if basis([]Item{a, b}, 7) == basis([]Item{a, {Key: "b", Token: "3"}}, 7) {
		t.Error("the basis ignores a changed token")
	}
	if basis([]Item{a, b}, 7) == basis([]Item{a, b}, 8) {
		t.Error("the basis ignores a newer history id")
	}
}

func TestConflicts(t *testing.T) {
	me, bob := uuid.New(), uuid.New()
	sc := conflictScope{kind: history.KindTerm, object: "t1", base: jsontext.Value(`{"n":"a"}`)}

	t.Run("own edits are not a conflict", func(t *testing.T) {
		got, newest := conflicts([]string{"term"}, []history.Edit{edit(5, history.KindTerm, "t1", &me, `{"n":"b"}`)}, sc, me)
		if len(got) != 0 {
			t.Errorf("got %v, want none", got)
		}
		if newest != 5 {
			t.Errorf("newest = %d, want 5", newest)
		}
	})
	t.Run("another person is named with the newest edit", func(t *testing.T) {
		edits := []history.Edit{
			edit(5, history.KindTerm, "t1", &bob, `{"n":"b"}`),
			edit(6, history.KindTerm, "t1", &me, `{"n":"c"}`),
			edit(7, history.KindTerm, "t1", &bob, `{"n":"d"}`),
		}
		c := conflicts1(t, "term", edits, sc, me)
		if c.Count != 2 || c.Actor == nil || *c.Actor != bob || !c.At.Equal(time.Unix(1007, 0)) {
			t.Errorf("conflict = %+v", c)
		}
	})
	t.Run("a nil actor counts as someone else", func(t *testing.T) {
		c := conflicts1(t, "term", []history.Edit{edit(5, history.KindTerm, "t1", nil, `{}`)}, sc, me)
		if c.Count != 1 || c.Actor != nil {
			t.Errorf("conflict = %+v", c)
		}
	})
	t.Run("a removal counts", func(t *testing.T) {
		e := edit(5, history.KindTerm, "t1", &bob, `{"n":"a"}`)
		e.Removed = true
		if c := conflicts1(t, "term", []history.Edit{e}, sc, me); c.Count != 1 {
			t.Errorf("conflict = %+v", c)
		}
	})
	t.Run("only the edits that touched the key count", func(t *testing.T) {
		keyed := sc
		keyed.touches = func(key string, prev, cur jsontext.Value) bool { return string(prev) != string(cur) }
		edits := []history.Edit{
			edit(5, history.KindTerm, "t1", &bob, `{"n":"a"}`), // same as the base: no change
			edit(6, history.KindTerm, "t1", &bob, `{"n":"b"}`),
		}
		if c := conflicts1(t, "name", edits, keyed, me); c.Count != 1 || !c.At.Equal(time.Unix(1006, 0)) {
			t.Errorf("conflict = %+v", c)
		}
	})
	t.Run("an item of a menu counts for the menu", func(t *testing.T) {
		menuScope := conflictScope{kind: history.KindMenu, object: "m1", withChildren: true, base: jsontext.Value(`{}`),
			touches: func(string, jsontext.Value, jsontext.Value) bool { return false }}
		c := conflicts1(t, "menu", []history.Edit{edit(5, history.KindMenuItem, "i1", &bob, `{}`)}, menuScope, me)
		if c.Count != 1 {
			t.Errorf("conflict = %+v", c)
		}
	})
}

func conflicts1(t *testing.T, key string, edits []history.Edit, sc conflictScope, user uuid.UUID) *Conflict {
	t.Helper()
	got, _ := conflicts([]string{key}, edits, sc, user)
	c := got[key]
	if c == nil {
		t.Fatal("no conflict, want one")
	}
	return c
}
