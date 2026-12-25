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
