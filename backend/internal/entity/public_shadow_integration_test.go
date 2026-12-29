//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"testing"
	"time"

	"hatamoto.dev/core/internal/contentsource"
)

// emptyEntities is a content source in which hatamoto_entities has no rows.
type emptyEntities struct{}

func (emptyEntities) At() (time.Time, bool) { return time.Time{}, true }
func (emptyEntities) ReadOnly() bool        { return true }
func (emptyEntities) Relation(table string) string {
	if table == "hatamoto_entities" {
		return "SELECT * FROM public.hatamoto_entities WHERE false"
	}
	return ""
}
func (emptyEntities) Tables() []string { return []string{"hatamoto_entities"} }
func (emptyEntities) Memo(_ string, build func() (any, error)) (any, error) {
	return build()
}

func TestPublicRepo_ShadowedReads(t *testing.T) {
	ctx := context.Background()
	db := newIntegrationDB(t)
	schemas := NewPostgresSchemaRepository(db)
	pub := NewPostgresPublicRepository(db)

	sch, err := schemas.Create(ctx, &CreateSchemaInput{Name: "shadow-doc", Slug: "shadow-doc", Schema: jsontext.Value(`{"type":"object","properties":{}}`)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = schemas.Delete(ctx, sch.ID) })
	id := seedRow(t, ctx, schemas, sch.ID, "shadow-page", "Shadow page", "")
	slugs := []string{"shadow-doc"}
	filter := ListFilter{SchemaSlugs: slugs}

	if _, err := pub.GetPublishedByID(ctx, id); err != nil {
		t.Fatalf("live GetPublishedByID: %v", err)
	}
	if got, err := pub.GetPublishedByPath(ctx, []string{"shadow-page"}, slugs); err != nil || got.ID != id {
		t.Fatalf("live GetPublishedByPath = %v, %v", got, err)
	}
	if items, total, err := pub.ListPublishedFiltered(ctx, filter, 1, 10); err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("live ListPublishedFiltered = %d items, total %d, %v", len(items), total, err)
	}

	sctx := contentsource.With(ctx, emptyEntities{})
	if _, err := pub.GetPublishedByID(sctx, id); err != ErrEntityNotFound {
		t.Fatalf("as-of GetPublishedByID err = %v, want not found", err)
	}
	if _, err := pub.GetPublishedByPath(sctx, []string{"shadow-page"}, slugs); err != ErrEntityNotFound {
		t.Fatalf("as-of GetPublishedByPath err = %v, want not found", err)
	}
	if items, total, err := pub.ListPublishedFiltered(sctx, filter, 1, 10); err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("as-of ListPublishedFiltered = %d items, total %d, %v; want empty", len(items), total, err)
	}
	if b, err := pub.ArchiveGroupBuckets(sctx, slugs, "published_year", 1); err != nil || len(b) != 0 {
		t.Fatalf("as-of ArchiveGroupBuckets = %v, %v; want empty", b, err)
	}
}
