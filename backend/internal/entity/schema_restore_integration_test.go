//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/jsonx"
)

func TestRestoreSchemaFields(t *testing.T) {
	ctx := database.WithUser(context.Background(), uuid.New())
	user, _ := database.GetUserID(ctx)
	db := newIntegrationDB(t)
	repo := NewPostgresSchemaRepository(db)
	svc := NewService(repo, NewPostgresEntityRepository(db), slog.Default())

	two := jsontext.Value(`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"string"}}}`)
	one := jsontext.Value(`{"type":"object","properties":{"a":{"type":"string"}}}`)
	sc, err := svc.CreateSchema(ctx, &CreateSchemaInput{Name: "Restore " + uuid.NewString()[:8], Schema: two})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = db.Pool().Exec(bg, `DELETE FROM hatamoto_entities WHERE schema_id = $1`, sc.ID)
		_ = repo.Delete(bg, sc.ID)
		_, _ = db.Pool().Exec(bg, `DELETE FROM hatamoto_history WHERE kind = 'entity_schema' AND object_id = $1`, sc.ID.String())
	})
	_, err = svc.CreateEntity(ctx, nil, &CreateEntityInput{SchemaID: sc.ID, Name: "row", Attributes: jsontext.Value(`{"a":"x","b":"y"}`)})
	if err != nil {
		t.Fatal(err)
	}
	entityRows := func() string {
		var out string
		if err := db.Pool().QueryRow(ctx, `SELECT coalesce(string_agg(t::text, '|' ORDER BY id), '') FROM hatamoto_entities t WHERE schema_id = $1`, sc.ID).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := entityRows()

	// The type moves on: the field b goes away and the name changes.
	newName := sc.Name + " renamed"
	moved, err := svc.UpdateSchema(ctx, sc.ID, &UpdateSchemaInput{Name: &newName, Schema: &one})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.RestoreSchemaFields(ctx, sc.ID, two, moved.UpdatedAt.Add(-time.Second)); !errors.Is(err, ErrSchemaMoved) {
		t.Fatalf("stale base: %v, want ErrSchemaMoved", err)
	}
	got, err := svc.GetSchema(ctx, sc.ID)
	if err != nil || string(got.Schema) != string(moved.Schema) {
		t.Fatalf("a refused restore wrote: %v %s", err, got.Schema)
	}

	restored, err := svc.RestoreSchemaFields(ctx, sc.ID, two, moved.UpdatedAt)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Name != newName {
		t.Errorf("name = %q, want the live %q", restored.Name, newName)
	}
	var props struct {
		Properties map[string]any `json:"properties"`
	}
	if err := jsonx.Unmarshal(restored.Schema, &props); err != nil || len(props.Properties) != 2 {
		t.Fatalf("restored fields = %s (%v)", restored.Schema, err)
	}
	if after := entityRows(); after != before {
		t.Fatalf("entries of the type changed:\n%s\n%s", before, after)
	}

	var actor *uuid.UUID
	if err := db.Pool().QueryRow(ctx, `SELECT changed_by FROM hatamoto_history WHERE kind = 'entity_schema' AND object_id = $1 AND valid_to IS NULL`, sc.ID.String()).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if actor == nil || *actor != user {
		t.Fatalf("changed_by = %v, want %v", actor, user)
	}
}

func TestRestoreSchemaFieldsRefusesBuiltin(t *testing.T) {
	ctx := context.Background()
	db := newIntegrationDB(t)
	svc := NewService(NewPostgresSchemaRepository(db), NewPostgresEntityRepository(db), slog.Default())
	var id uuid.UUID
	var updated time.Time
	var fields jsontext.Value
	if err := db.Pool().QueryRow(ctx, `SELECT id, updated_at, schema FROM hatamoto_entity_schemas WHERE is_builtin AND slug <> $1 LIMIT 1`, PersonSchemaSlug).Scan(&id, &updated, &fields); err != nil {
		t.Skipf("no built-in type besides person: %v", err)
	}
	if _, err := svc.RestoreSchemaFields(ctx, id, fields, updated); !errors.Is(err, ErrCannotModifyBuiltin) {
		t.Fatalf("built-in: %v, want ErrCannotModifyBuiltin", err)
	}
}
