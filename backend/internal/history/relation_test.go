package history

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestRelationCoversEveryTable(t *testing.T) {
	at := time.Date(2026, 3, 4, 5, 6, 7, 123456789, time.FixedZone("x", 3600))
	tables := Tables()
	if len(tables) != len(tableKinds) {
		t.Fatalf("Tables() has %d entries, tableKinds %d", len(tables), len(tableKinds))
	}
	for _, tb := range tables {
		rel, ok := Relation(tb, at)
		if !ok || rel == "" {
			t.Fatalf("%s: no relation", tb)
		}
		if !strings.Contains(rel, `'2026-03-04T04:06:07.123456Z'::pg_catalog.timestamptz`) {
			t.Errorf("%s: literal is not UTC microseconds with Z: %s", tb, rel)
		}
	}
}

func TestRelationUnknownTable(t *testing.T) {
	if rel, ok := Relation("hatamoto_comments", time.Now()); ok || rel != "" {
		t.Fatalf("got %q, %v", rel, ok)
	}
}

func TestRelationQualifiesTables(t *testing.T) {
	bare := regexp.MustCompile(`(^|[^.\w])hatamoto_\w+`)
	for _, tb := range Tables() {
		rel, _ := Relation(tb, time.Now())
		if m := bare.FindString(rel); m != "" {
			t.Errorf("%s: unqualified table name %q in %s", tb, m, rel)
		}
	}
}

func TestRelationWithDefaults(t *testing.T) {
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	rel, _ := RelationWith("hatamoto_menus", at, Defaults{"hatamoto_menus": {"c5": "'x'::text", "bad": "now()", "Bad\"": "'y'"}})
	if !strings.Contains(rel, `'c5', pg_catalog.to_jsonb('x'::text)`) {
		t.Errorf("literal default missing: %s", rel)
	}
	if strings.Contains(rel, "now()") || strings.Contains(rel, "'y'") {
		t.Errorf("unsafe default spliced: %s", rel)
	}
	ent, _ := RelationWith("hatamoto_entities", at, Defaults{"hatamoto_entities": {"version": "0"}})
	if n := strings.Count(ent, `'version'`); n != 1 || !strings.Contains(ent, `'version', 1`) {
		t.Errorf("fixed default overridden: %s", ent)
	}
	for _, tb := range Tables() {
		a, _ := Relation(tb, at)
		b, _ := RelationWith(tb, at, nil)
		if a != b {
			t.Errorf("%s: Relation differs from RelationWith(nil)", tb)
		}
	}
}

func TestRelationEntityPushDown(t *testing.T) {
	at := time.Now()
	for _, tb := range Tables() {
		rel, _ := Relation(tb, at)
		has := strings.Contains(rel, `(h.snapshot ->> 'slug')`) &&
			strings.Contains(rel, `CASE WHEN h.kind = 'entity_published' THEN h.object_id::uuid END`)
		if has != (tb == "hatamoto_entities") {
			t.Errorf("%s: push-down quals present = %v", tb, has)
		}
	}
}
