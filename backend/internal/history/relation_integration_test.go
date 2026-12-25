//go:build integration

package history

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRelationsRunAndShowThePast(t *testing.T) {
	db := newHistoryDB(t)
	ctx := context.Background()
	ensureSiteConfig(t, db)

	for _, tb := range Tables() {
		rel, _ := Relation(tb, time.Now())
		rows, err := db.Pool().Query(ctx, `SELECT * FROM (`+rel+`) x LIMIT 1`)
		if err != nil {
			t.Fatalf("%s: %v", tb, err)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatalf("%s: %v", tb, err)
		}
	}

	schemaID := uuid.New()
	pre := uuid.NewString()[:8]
	mustExec(t, db, `INSERT INTO hatamoto_entity_schemas (id, name, slug, schema, settings) VALUES ($1, $2, $2, '{"type":"object"}', '{}')`, schemaID, "s-"+pre)
	entID := uuid.New()
	t.Cleanup(func() {
		mustExec(t, db, `DELETE FROM hatamoto_entities WHERE id = $1`, entID)
		mustExec(t, db, `DELETE FROM hatamoto_entity_schemas WHERE id = $1`, schemaID)
		mustExec(t, db, `DELETE FROM hatamoto_history WHERE (kind = 'entity_published' AND object_id = $1) OR (kind = 'entity_schema' AND object_id = $2)`, entID.String(), schemaID.String())
	})
	mustExec(t, db, `INSERT INTO hatamoto_entities (id, schema_id, name, slug, status, published_at) VALUES ($1, $2, 'old', $3, 'published', now())`, entID, schemaID, "e-"+pre)
	at := mark(t, db)
	mustExec(t, db, `UPDATE hatamoto_entities SET name = 'new' WHERE id = $1`, entID)

	rel, _ := Relation("hatamoto_entities", at)
	var name string
	if err := db.Pool().QueryRow(ctx, `WITH hatamoto_entities AS (`+rel+`) SELECT name FROM hatamoto_entities WHERE id = $1`, entID).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "old" {
		t.Fatalf("name at T = %q, want old", name)
	}
}

func TestEarliest(t *testing.T) {
	db := newHistoryDB(t)
	ensureSiteConfig(t, db)
	got, ok, err := NewStore(db).Earliest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !ok || got.After(time.Now()) {
		t.Fatalf("Earliest = %v, %v", got, ok)
	}
}
