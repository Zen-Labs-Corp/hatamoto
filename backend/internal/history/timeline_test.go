package history

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestFoldMergesBurst(t *testing.T) {
	base := time.Date(2026, 3, 1, 12, 0, 10, 0, time.UTC)
	evs := []event{
		{id: 5, kind: KindMenuItem, verb: VerbChanged, at: base},
		{id: 4, kind: KindMenuItem, verb: VerbChanged, at: base.Add(-time.Second)},
		{id: 3, kind: KindMenuItem, verb: VerbChanged, at: base.Add(-2 * time.Second)},
	}
	got, cur := fold(evs, 10)
	if len(got) != 1 || got[0].Count != 3 || !got[0].At.Equal(base) {
		t.Fatalf("got %+v", got)
	}
	if cur == nil || cur.ID != 3 {
		t.Fatalf("cursor %+v", cur)
	}
}

func TestFoldMarksMixedObjects(t *testing.T) {
	base := time.Date(2026, 3, 1, 12, 0, 10, 0, time.UTC)
	same, _ := fold([]event{{id: 2, kind: KindTerm, objectID: "1", verb: VerbChanged, at: base}, {id: 1, kind: KindTerm, objectID: "1", verb: VerbChanged, at: base}}, 10)
	if len(same) != 1 || same[0].Mixed {
		t.Errorf("one object twice: %+v", same)
	}
	mixed, _ := fold([]event{{id: 2, kind: KindTerm, objectID: "1", verb: VerbChanged, at: base}, {id: 1, kind: KindTerm, objectID: "2", verb: VerbChanged, at: base}}, 10)
	if len(mixed) != 1 || !mixed[0].Mixed || mixed[0].Count != 2 {
		t.Errorf("two objects: %+v", mixed)
	}
}

func TestFoldSplits(t *testing.T) {
	base := time.Date(2026, 3, 1, 12, 0, 10, 0, time.UTC)
	a, b := uuid.New(), uuid.New()
	cases := map[string][]event{
		"kind":   {{id: 2, kind: KindMenu, verb: VerbChanged, at: base}, {id: 1, kind: KindMenuItem, verb: VerbChanged, at: base}},
		"verb":   {{id: 2, kind: KindMenu, verb: VerbAdded, at: base}, {id: 1, kind: KindMenu, verb: VerbChanged, at: base}},
		"actor":  {{id: 2, kind: KindMenu, verb: VerbChanged, at: base, actor: &a}, {id: 1, kind: KindMenu, verb: VerbChanged, at: base, actor: &b}},
		"nil":    {{id: 2, kind: KindMenu, verb: VerbChanged, at: base, actor: &a}, {id: 1, kind: KindMenu, verb: VerbChanged, at: base}},
		"parent": {{id: 2, kind: KindMenuItem, verb: VerbChanged, at: base, parent: "a"}, {id: 1, kind: KindMenuItem, verb: VerbChanged, at: base, parent: "b"}},
		"gap":    {{id: 2, kind: KindMenu, verb: VerbChanged, at: base}, {id: 1, kind: KindMenu, verb: VerbChanged, at: base.Add(-3 * time.Second)}},
	}
	for name, evs := range cases {
		if got, _ := fold(evs, 10); len(got) != 2 {
			t.Errorf("%s: want 2 changes, got %+v", name, got)
		}
	}
}

func TestFoldLimit(t *testing.T) {
	base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	evs := []event{
		{id: 4, kind: KindMenu, verb: VerbChanged, at: base},
		{id: 3, kind: KindMenu, verb: VerbChanged, at: base.Add(-time.Second)},
		{id: 2, kind: KindTerm, verb: VerbAdded, at: base.Add(-time.Minute)},
		{id: 1, kind: KindTerm, verb: VerbRemoved, at: base.Add(-time.Hour), ended: true},
	}
	got, cur := fold(evs, 2)
	if len(got) != 2 || got[0].Count != 2 || got[1].Kind != KindTerm {
		t.Fatalf("got %+v", got)
	}
	if cur == nil || cur.ID != 2 || cur.End {
		t.Fatalf("cursor %+v", cur)
	}
	if got, cur := fold(nil, 2); len(got) != 0 || cur != nil {
		t.Fatalf("empty: %+v %+v", got, cur)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	for _, end := range []bool{false, true} {
		c := Cursor{At: time.Date(2026, 3, 1, 12, 0, 0, 123456000, time.UTC), ID: 42, End: end}
		got := DecodeCursor(c.Encode())
		if got == nil || !got.At.Equal(c.At) || got.ID != 42 || got.End != end {
			t.Fatalf("round trip %+v -> %+v", c, got)
		}
	}
	for _, bad := range []string{"", "x", "1.2", "a.2.s", "1.b.s", "1.2.x", "1.2.s.s"} {
		if DecodeCursor(bad) != nil {
			t.Errorf("%q decoded", bad)
		}
	}
}
