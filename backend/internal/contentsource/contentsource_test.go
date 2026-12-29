package contentsource

import (
	"context"
	"testing"
	"time"
)

type fake struct {
	rels   map[string]string
	order  []string
	ro     bool
	memo   map[string]any
	atTime time.Time
}

func (f *fake) At() (time.Time, bool)        { return f.atTime, true }
func (f *fake) ReadOnly() bool               { return f.ro }
func (f *fake) Relation(table string) string { return f.rels[table] }
func (f *fake) Tables() []string             { return f.order }
func (f *fake) Memo(key string, build func() (any, error)) (any, error) {
	if v, ok := f.memo[key]; ok {
		return v, nil
	}
	v, err := build()
	if err != nil {
		return nil, err
	}
	f.memo[key] = v
	return v, nil
}

func newFake() *fake {
	return &fake{
		rels: map[string]string{
			"hatamoto_entities": "SELECT 1 AS e",
			"hatamoto_menus":    "SELECT 2 AS m",
		},
		order: []string{"hatamoto_entities", "hatamoto_menus"},
		memo:  map[string]any{},
	}
}

type otherKey struct{}

func TestFromWithWithoutReadOnly(t *testing.T) {
	bg := context.Background()
	if From(bg) != nil {
		t.Fatal("background ctx must be live")
	}
	f := newFake()
	ctx := With(bg, f)
	if From(ctx) != Source(f) {
		t.Fatal("round trip lost the source")
	}
	if ReadOnly(ctx) || ReadOnly(bg) {
		t.Fatal("ReadOnly must be false for a writable source and live")
	}
	f.ro = true
	if !ReadOnly(ctx) {
		t.Fatal("ReadOnly must follow the source")
	}
	if From(Without(ctx)) != nil || ReadOnly(Without(ctx)) {
		t.Fatal("Without must make ctx live")
	}
	if Without(bg) != bg {
		t.Fatal("Without on a live ctx must return it as is")
	}
}

func TestShadowLiveIsFree(t *testing.T) {
	ctx := context.WithValue(context.Background(), otherKey{}, "x")
	q := "SELECT * FROM hatamoto_entities"
	if got := Shadow(ctx, q); got != q {
		t.Fatalf("live Shadow changed the statement: %q", got)
	}
	if n := testing.AllocsPerRun(100, func() { _ = Shadow(ctx, q) }); n != 0 {
		t.Fatalf("live Shadow allocates %v", n)
	}
}

func TestShadowAsOf(t *testing.T) {
	ctx := With(context.Background(), newFake())
	cases := []struct{ name, in, want string }{
		{"plain", "SELECT * FROM hatamoto_entities",
			"WITH hatamoto_entities AS (SELECT 1 AS e) SELECT * FROM hatamoto_entities"},
		{"two tables, leading space", "\n SELECT * FROM hatamoto_menus m JOIN hatamoto_entities e ON true",
			"WITH hatamoto_entities AS (SELECT 1 AS e), hatamoto_menus AS (SELECT 2 AS m) SELECT * FROM hatamoto_menus m JOIN hatamoto_entities e ON true"},
		{"with", "with a AS (SELECT 1) SELECT * FROM a, hatamoto_entities",
			"WITH hatamoto_entities AS (SELECT 1 AS e), a AS (SELECT 1) SELECT * FROM a, hatamoto_entities"},
		{"with recursive", "WITH RECURSIVE c AS (SELECT id FROM hatamoto_entities UNION SELECT id FROM c) SELECT * FROM c",
			"WITH RECURSIVE hatamoto_entities AS (SELECT 1 AS e), c AS (SELECT id FROM hatamoto_entities UNION SELECT id FROM c) SELECT * FROM c"},
		{"with newline", "WITH\n  a AS (SELECT 1)\nSELECT * FROM a, hatamoto_entities",
			"WITH hatamoto_entities AS (SELECT 1 AS e), a AS (SELECT 1)\nSELECT * FROM a, hatamoto_entities"},
		{"with recursive tab and newline", "WITH\tRECURSIVE\nc AS (SELECT id FROM hatamoto_entities) SELECT * FROM c",
			"WITH RECURSIVE hatamoto_entities AS (SELECT 1 AS e), c AS (SELECT id FROM hatamoto_entities) SELECT * FROM c"},
		{"leading comments", "-- note\n/* x */ WITH a AS (SELECT 1) SELECT * FROM a, hatamoto_entities",
			"WITH hatamoto_entities AS (SELECT 1 AS e), a AS (SELECT 1) SELECT * FROM a, hatamoto_entities"},
		{"leading comment, plain", "-- note\nSELECT * FROM hatamoto_entities",
			"WITH hatamoto_entities AS (SELECT 1 AS e) SELECT * FROM hatamoto_entities"},
		{"leading comment, update", "-- note\nUPDATE hatamoto_entities SET name = 'x'", "-- note\nUPDATE hatamoto_entities SET name = 'x'"},
		{"identifier starting with with", "SELECT * FROM withdrawals, hatamoto_entities",
			"WITH hatamoto_entities AS (SELECT 1 AS e) SELECT * FROM withdrawals, hatamoto_entities"},
		{"longer name", "SELECT * FROM hatamoto_entity_schemas", "SELECT * FROM hatamoto_entity_schemas"},
		{"prefix of other", "SELECT * FROM hatamoto_menu_items", "SELECT * FROM hatamoto_menu_items"},
		{"qualified", "SELECT * FROM public.hatamoto_entities", "SELECT * FROM public.hatamoto_entities"},
		{"update", "UPDATE hatamoto_entities SET name = 'x'", "UPDATE hatamoto_entities SET name = 'x'"},
		{"absent", "SELECT 1", "SELECT 1"},
	}
	for _, c := range cases {
		if got := Shadow(ctx, c.in); got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}
}

func TestShadowSkipsLiveRelation(t *testing.T) {
	f := newFake()
	f.rels["hatamoto_menus"] = ""
	got := Shadow(With(context.Background(), f), "SELECT * FROM hatamoto_menus")
	if got != "SELECT * FROM hatamoto_menus" {
		t.Fatalf("got %q", got)
	}
}
