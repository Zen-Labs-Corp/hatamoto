//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
)

// Creating, updating and deleting a schema as a signed-in user stamps that
// user on the entity_schema history rows.
func TestHistoryActor_Schema_Integration(t *testing.T) {
	db := newIntegrationDB(t)
	pool := db.Pool()
	repo := NewPostgresSchemaRepository(db)
	actor := uuid.New()
	ctx := database.WithUser(context.Background(), actor)

	slug := "actor-it-" + uuid.NewString()[:8]
	s, err := repo.Create(ctx, &CreateSchemaInput{Name: "Actor IT", Slug: slug, Schema: jsontext.Value(`{"type":"object"}`)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM hatamoto_entity_schemas WHERE id = $1`, s.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM hatamoto_history WHERE kind = 'entity_schema' AND object_id = $1`, s.ID.String())
	})

	changedBy := func() *uuid.UUID {
		t.Helper()
		var got *uuid.UUID
		if err := pool.QueryRow(context.Background(), `SELECT changed_by FROM hatamoto_history
			WHERE kind = 'entity_schema' AND object_id = $1 AND valid_to IS NULL`, s.ID.String()).Scan(&got); err != nil {
			t.Fatalf("open entity_schema history row: %v", err)
		}
		return got
	}
	if got := changedBy(); got == nil || *got != actor {
		t.Fatalf("create: changed_by = %v, want %s", got, actor)
	}

	other := uuid.New()
	name := "Actor IT renamed"
	if _, err := repo.Update(database.WithUser(context.Background(), other), s.ID, &UpdateSchemaInput{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if got := changedBy(); got == nil || *got != other {
		t.Fatalf("update: changed_by = %v, want %s", got, other)
	}

	if err := repo.Delete(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	var endedBy *uuid.UUID
	if err := pool.QueryRow(context.Background(), `SELECT ended_by FROM hatamoto_history
		WHERE kind = 'entity_schema' AND object_id = $1 AND valid_to IS NOT NULL
		ORDER BY id DESC LIMIT 1`, s.ID.String()).Scan(&endedBy); err != nil {
		t.Fatalf("closed entity_schema history row: %v", err)
	}
	if endedBy == nil || *endedBy != actor {
		t.Fatalf("delete: ended_by = %v, want %s", endedBy, actor)
	}
}
