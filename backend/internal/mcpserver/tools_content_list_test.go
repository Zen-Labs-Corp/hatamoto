package mcpserver

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"

	hmauth "hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

type listSchemaRepo struct {
	entity.SchemaRepository
	schemas   []*entity.EntitySchema
	listCalls int
	listErr   error
}

func (r *listSchemaRepo) List(context.Context) ([]*entity.EntitySchema, error) {
	r.listCalls++
	if r.listErr != nil {
		return nil, r.listErr
	}
	return r.schemas, nil
}

func (r *listSchemaRepo) GetBySlug(_ context.Context, slug string) (*entity.EntitySchema, error) {
	for _, sc := range r.schemas {
		if sc.Slug == slug {
			return sc, nil
		}
	}
	return nil, entity.ErrSchemaNotFound
}

type listEntityRepo struct {
	entity.EntityRepository
	items []*entity.Entity
}

func (r *listEntityRepo) ListWithOffset(_ context.Context, filter *entity.ListEntitiesFilter, page *entity.OffsetPage) (*entity.OffsetPagedResult[*entity.Entity], error) {
	out := make([]*entity.Entity, 0, len(r.items))
	for _, e := range r.items {
		if filter != nil && filter.SchemaID != nil && e.SchemaID != *filter.SchemaID {
			continue
		}
		// Copy without populating e.Schema to mirror PostgresEntityRepository.ListWithOffset.
		cp := *e
		cp.Schema = nil
		out = append(out, &cp)
	}
	return &entity.OffsetPagedResult[*entity.Entity]{
		Items:      out,
		Total:      len(out),
		Page:       max(page.Page, 1),
		Limit:      page.Limit,
		TotalPages: 1,
	}, nil
}

func newEntitiesListDeps(schemas []*entity.EntitySchema, items []*entity.Entity, listErr error) (Deps, *listSchemaRepo) {
	sr := &listSchemaRepo{schemas: schemas, listErr: listErr}
	er := &listEntityRepo{items: items}
	svc := entity.NewService(sr, er, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return Deps{Entities: svc}, sr
}

func TestEntitiesListPopulatesSchemaSlugs(t *testing.T) {
	post := &entity.EntitySchema{ID: uuid.New(), Slug: "post", Name: "Post"}
	page := &entity.EntitySchema{ID: uuid.New(), Slug: "page", Name: "Page"}
	recipe := &entity.EntitySchema{ID: uuid.New(), Slug: "recette", Name: "Recette"}

	items := []*entity.Entity{
		{ID: uuid.New(), SchemaID: post.ID, Name: "Budget trip", Slug: "budget-trip", Status: entity.StatusPublished},
		{ID: uuid.New(), SchemaID: page.ID, Name: "About", Slug: "about", Status: entity.StatusPublished},
		{ID: uuid.New(), SchemaID: recipe.ID, Name: "Tacos", Slug: "tacos", Status: entity.StatusDraft},
	}
	d, sr := newEntitiesListDeps([]*entity.EntitySchema{post, page, recipe}, items, nil)

	text, isErr := callSEO(t, []hmauth.APIKeyScope{hmauth.ScopeReadEntities}, d, "entities_list", map[string]any{})
	if isErr {
		t.Fatalf("entities_list error: %s", text)
	}
	var out struct {
		Items []entitySummary `json:"items"`
		Total int             `json:"total"`
	}
	if err := jsonx.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, text)
	}
	if out.Total != 3 || len(out.Items) != 3 {
		t.Fatalf("got %d/%d items, want 3", len(out.Items), out.Total)
	}
	want := map[string]string{
		"Budget trip": "post",
		"About":       "page",
		"Tacos":       "recette",
	}
	for _, it := range out.Items {
		if it.Schema != want[it.Name] {
			t.Errorf("entity %q schema = %q, want %q", it.Name, it.Schema, want[it.Name])
		}
	}
	if sr.listCalls != 1 {
		t.Errorf("ListSchemas calls = %d, want 1 (no N+1)", sr.listCalls)
	}
}

func TestEntitiesListWithSchemaFilterPopulatesSlugWithoutListingAllSchemas(t *testing.T) {
	post := &entity.EntitySchema{ID: uuid.New(), Slug: "post", Name: "Post"}
	page := &entity.EntitySchema{ID: uuid.New(), Slug: "page", Name: "Page"}

	items := []*entity.Entity{
		{ID: uuid.New(), SchemaID: post.ID, Name: "News", Slug: "news", Status: entity.StatusPublished},
		{ID: uuid.New(), SchemaID: page.ID, Name: "Contact", Slug: "contact", Status: entity.StatusPublished},
	}
	d, sr := newEntitiesListDeps([]*entity.EntitySchema{post, page}, items, nil)

	text, isErr := callSEO(t, []hmauth.APIKeyScope{hmauth.ScopeReadEntities}, d, "entities_list", map[string]any{"schema": "page"})
	if isErr {
		t.Fatalf("entities_list error: %s", text)
	}
	var out struct {
		Items []entitySummary `json:"items"`
	}
	if err := jsonx.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(out.Items) != 1 || out.Items[0].Name != "Contact" || out.Items[0].Schema != "page" {
		t.Fatalf("items = %+v, want Contact with schema=page", out.Items)
	}
	if sr.listCalls != 0 {
		t.Errorf("ListSchemas calls = %d, want 0 when filtering by schema", sr.listCalls)
	}
}

func TestEntitiesListEmptySkipsSchemaListing(t *testing.T) {
	post := &entity.EntitySchema{ID: uuid.New(), Slug: "post", Name: "Post"}
	d, sr := newEntitiesListDeps([]*entity.EntitySchema{post}, nil, nil)

	text, isErr := callSEO(t, []hmauth.APIKeyScope{hmauth.ScopeReadEntities}, d, "entities_list", map[string]any{})
	if isErr {
		t.Fatalf("entities_list error: %s", text)
	}
	if sr.listCalls != 0 {
		t.Errorf("ListSchemas calls = %d, want 0 for empty list", sr.listCalls)
	}
}

func TestEntitiesListPropagatesListSchemasError(t *testing.T) {
	post := &entity.EntitySchema{ID: uuid.New(), Slug: "post", Name: "Post"}
	items := []*entity.Entity{
		{ID: uuid.New(), SchemaID: post.ID, Name: "News", Slug: "news", Status: entity.StatusDraft},
	}
	d, _ := newEntitiesListDeps([]*entity.EntitySchema{post}, items, errors.New("schema store unavailable"))

	text, isErr := callSEO(t, []hmauth.APIKeyScope{hmauth.ScopeReadEntities}, d, "entities_list", map[string]any{})
	if !isErr {
		t.Fatalf("expected error when ListSchemas fails, got success: %s", text)
	}
}
