//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"
)

func TestListPublishedFiltered_ArrayAttr(t *testing.T) {
	ctx := context.Background()
	db := newIntegrationDB(t)
	schemas := NewPostgresSchemaRepository(db)
	sch := fmt.Sprintf("tda-%s", uuid.NewString()[:8])
	schema, err := schemas.Create(ctx, &CreateSchemaInput{Name: sch, Slug: sch, Schema: jsontext.Value(`{"type":"object","properties":{}}`)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = schemas.Delete(ctx, schema.ID) })
	seedAttrs(t, ctx, schemas, schema.ID, "list-ab", "AB", `{"tags":["a","b"],"n":[1,2],"flag":[true]}`, "published")
	seedAttrs(t, ctx, schemas, schema.ID, "list-c", "C", `{"tags":["c"]}`, "published")
	seedAttrs(t, ctx, schemas, schema.ID, "scalar-a", "SA", `{"tags":"a","n":1,"flag":true}`, "published")
	seedAttrs(t, ctx, schemas, schema.ID, "none", "N", `{}`, "published")
	ref, other := uuid.NewString(), uuid.NewString()
	seedAttrs(t, ctx, schemas, schema.ID, "refs-ab", "R", fmt.Sprintf(`{"refs":[%q,%q]}`, ref, other), "published")
	repo := NewPostgresPublicRepository(db)

	check := func(name string, f ListFilter, want ...string) {
		t.Helper()
		f.SchemaSlugs = []string{sch}
		items, total, err := repo.ListPublishedFiltered(ctx, f, 1, 50)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := slugsOf(items)
		slices.Sort(got)
		if !slices.Equal(got, want) || total != len(items) {
			t.Errorf("%s = %v total %d, want %v", name, got, total, want)
		}
	}
	eq := func(k, v string) ListFilter { return ListFilter{Attr: k, AttrEq: v, AttrEqSet: true} }
	check("tags=a", eq("tags", "a"), "list-ab", "scalar-a")
	check("tags=c", eq("tags", "c"), "list-c")
	check("n=1", eq("n", "1"), "list-ab", "scalar-a")
	check("flag=true", eq("flag", "true"), "list-ab", "scalar-a")
	check("tags=z", eq("tags", "z"))
	check("refs contains uuid", eq("refs", ref), "refs-ab")
	check("cond eq tags=a", ListFilter{Conds: []AttrCond{{Key: "tags", Op: CondEq, Text: "a"}}}, "list-ab", "scalar-a")
	check("cond ne tags=a", ListFilter{Conds: []AttrCond{{Key: "tags", Op: CondNe, Text: "a"}}}, "list-c")
}

func TestListPublishedFiltered_Slugs(t *testing.T) {
	ctx := context.Background()
	db := newIntegrationDB(t)
	schemas := NewPostgresSchemaRepository(db)
	sch := fmt.Sprintf("tds-%s", uuid.NewString()[:8])
	schema, err := schemas.Create(ctx, &CreateSchemaInput{Name: sch, Slug: sch, Schema: jsontext.Value(`{"type":"object","properties":{}}`)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = schemas.Delete(ctx, schema.ID) })
	seedAttrs(t, ctx, schemas, schema.ID, "slug-a", "A", `{}`, "published")
	seedAttrs(t, ctx, schemas, schema.ID, "slug-b", "B", `{}`, "published")
	seedAttrs(t, ctx, schemas, schema.ID, "slug-draft", "D", `{}`, "draft")
	repo := NewPostgresPublicRepository(db)

	check := func(name string, slugs []string, want ...string) {
		t.Helper()
		items, total, err := repo.ListPublishedFiltered(ctx, ListFilter{SchemaSlugs: []string{sch}, Slugs: slugs}, 1, 50)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := slugsOf(items)
		slices.Sort(got)
		if !slices.Equal(got, want) || total != len(items) {
			t.Errorf("%s = %v total %d, want %v", name, got, total, want)
		}
	}
	check("published and draft", []string{"slug-a", "slug-draft"}, "slug-a")
	check("both published", []string{"slug-b", "slug-a", "missing"}, "slug-a", "slug-b")
	check("empty non-nil", []string{})
	check("nil is unrestricted", nil, "slug-a", "slug-b")
}
