//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

// ListBySlug returns the rows of every type that share a slug, not just one.
func TestListBySlugReturnsEveryType(t *testing.T) {
	ctx := context.Background()
	db := newIntegrationDB(t)
	schemas := NewPostgresSchemaRepository(db)
	repo := NewPostgresEntityRepository(db)
	slug := "dup-" + uuid.NewString()[:8]
	want := map[uuid.UUID]bool{}
	for i := range 2 {
		name := fmt.Sprintf("t%d-%s", i, slug)
		sc, err := schemas.Create(ctx, &CreateSchemaInput{Name: name, Slug: name, Schema: jsontext.Value(`{"type":"object","properties":{}}`)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = schemas.Delete(ctx, sc.ID) })
		e, err := repo.Create(ctx, nil, &CreateEntityInput{SchemaID: sc.ID, Name: name, Slug: slug, Attributes: jsontext.Value(`{}`)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = repo.Delete(ctx, e.ID) })
		want[e.ID] = true
	}
	rows, err := repo.ListBySlug(ctx, slug)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	for _, r := range rows {
		if !want[r.ID] || r.Schema == nil {
			t.Errorf("unexpected row %v (schema %v)", r.ID, r.Schema)
		}
	}
}
