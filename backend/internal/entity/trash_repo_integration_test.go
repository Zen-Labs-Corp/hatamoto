//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/menu"
)

// trashRig is a content type with helpers to create, count and read rows around Trash.
type trashRig struct {
	t      *testing.T
	repo   *PostgresEntityRepository
	schema *EntitySchema
	sql    func(q string, args ...any)
	one    func(q string, args ...any) (n int)
}

func newTrashRig(t *testing.T, slugPrefix string) *trashRig {
	t.Helper()
	ctx := context.Background()
	db := newIntegrationDB(t)
	schemas := NewPostgresSchemaRepository(db)
	slug := slugPrefix + "-" + uuid.NewString()[:8]
	schema, err := schemas.Create(ctx, &CreateSchemaInput{Name: slug, Slug: slug, Schema: jsontext.Value(`{"type":"object","properties":{}}`)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_entities WHERE schema_id = $1`, schema.ID)
		_ = schemas.Delete(ctx, schema.ID)
	})
	return &trashRig{
		t: t, repo: NewPostgresEntityRepository(db), schema: schema,
		sql: func(q string, args ...any) {
			t.Helper()
			if _, err := db.Pool().Exec(ctx, q, args...); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		},
		one: func(q string, args ...any) (n int) {
			t.Helper()
			if err := db.Pool().QueryRow(ctx, q, args...).Scan(&n); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
			return n
		},
	}
}

// mk creates a published entity of the rig's schema.
func (r *trashRig) mk(slug string) *Entity {
	r.t.Helper()
	ctx := context.Background()
	e, err := r.repo.Create(ctx, nil, &CreateEntityInput{SchemaID: r.schema.ID, Name: slug, Slug: slug, Attributes: jsontext.Value(`{}`)})
	if err != nil {
		r.t.Fatalf("create %s: %v", slug, err)
	}
	if _, err := r.repo.UpdateStatus(ctx, e.ID, nil, StatusPublished); err != nil {
		r.t.Fatal(err)
	}
	return e
}

func (r *trashRig) status(id uuid.UUID) (status, slug string) {
	r.t.Helper()
	row := r.repo.db.Pool().QueryRow(context.Background(), `SELECT status, slug FROM hatamoto_entities WHERE id = $1`, id)
	if err := row.Scan(&status, &slug); err != nil {
		r.t.Fatal(err)
	}
	return status, slug
}

func TestEntityTrashRepo_Integration(t *testing.T) {
	ctx := context.Background()
	r := newTrashRig(t, "trash")
	slug := "page-" + uuid.NewString()[:8]
	e := r.mk(slug)
	for i := range 3 {
		name := fmt.Sprintf("v%d", i)
		if _, err := r.repo.Update(ctx, e.ID, nil, &UpdateEntityInput{Name: &name, Attributes: ptr(jsontext.Value(fmt.Sprintf(`{"n":%d}`, i)))}); err != nil {
			t.Fatal(err)
		}
	}
	versions := func() int {
		return r.one(`SELECT count(*) FROM hatamoto_entity_versions WHERE entity_id = $1`, e.ID)
	}
	wantVersions := versions()
	if wantVersions < 3 {
		t.Fatalf("versions = %d, want at least 3", wantVersions)
	}
	termID := uuid.New()
	r.sql(`INSERT INTO hatamoto_terms (id, kind, slug, name) VALUES ($1, 'tag', $2, $2)`, termID, "t-"+termID.String()[:8])
	t.Cleanup(func() { r.sql(`DELETE FROM hatamoto_terms WHERE id = $1`, termID) })
	r.sql(`INSERT INTO hatamoto_entity_terms (entity_id, term_id) VALUES ($1, $2)`, e.ID, termID)
	menuID := uuid.New()
	r.sql(`INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, 'm', $2)`, menuID, "m-"+menuID.String()[:8])
	t.Cleanup(func() { r.sql(`DELETE FROM hatamoto_menus WHERE id = $1`, menuID) })
	r.sql(`INSERT INTO hatamoto_menu_items (menu_id, label, link_type, entity_id) VALUES ($1, 'x', 'entity', $2)`, menuID, e.ID)
	menus := menu.NewPostgresRepository(r.repo.db)
	menuSlug := func() *string {
		m, err := menus.GetMenuWithItems(ctx, menuID)
		if err != nil || len(m.Items) != 1 {
			t.Fatalf("menu = %+v, %v", m, err)
		}
		return m.Items[0].EntitySlug
	}
	if s := menuSlug(); s == nil || *s != slug {
		t.Fatalf("menu slug before = %v", s)
	}

	if err := r.repo.Trash(ctx, e.ID, nil); err != nil {
		t.Fatalf("trash: %v", err)
	}
	st, renamed := r.status(e.ID)
	if st != "trashed" || renamed == slug {
		t.Fatalf("after trash status=%s slug=%s", st, renamed)
	}
	if n := r.one(`SELECT count(*) FROM hatamoto_entities WHERE id = $1 AND trash_state->>'slug' = $2`, e.ID, slug); n != 1 {
		t.Errorf("trash_state.slug not the old slug")
	}
	if got := versions(); got != wantVersions {
		t.Errorf("versions after trash = %d, want %d", got, wantVersions)
	}
	if n := r.one(`SELECT count(*) FROM hatamoto_entity_terms WHERE entity_id = $1`, e.ID); n != 1 {
		t.Errorf("terms after trash = %d", n)
	}
	if _, err := r.repo.GetByID(ctx, e.ID); !errors.Is(err, ErrEntityNotFound) {
		t.Errorf("GetByID of a trashed entity: %v", err)
	}
	if _, err := r.repo.GetTrashed(ctx, e.ID); err != nil {
		t.Errorf("GetTrashed: %v", err)
	}
	if prev, err := r.repo.TrashedPreviousStatus(ctx, e.ID); err != nil || prev != StatusPublished {
		t.Errorf("previous status = %q, %v", prev, err)
	}
	if s := menuSlug(); s != nil {
		t.Errorf("menu slug while trashed = %v, want nil", *s)
	}
	list, err := r.repo.ListTrashed(ctx, nil, 500)
	found := false
	for _, it := range list {
		found = found || (it.ID == e.ID && it.Slug == slug && it.PrevStatus == StatusPublished)
	}
	if err != nil || !found {
		t.Errorf("ListTrashed found=%v err=%v", found, err)
	}

	// The address is free again; restoring while it is taken is refused.
	other := r.mk(slug)
	if _, err := r.repo.Restore(ctx, e.ID); !errors.Is(err, ErrSlugAlreadyExists) {
		t.Fatalf("restore onto a taken slug: %v", err)
	}
	if err := r.repo.Delete(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	back, err := r.repo.Restore(ctx, e.ID)
	if err != nil || back.Status != StatusPublished || back.Slug != slug {
		t.Fatalf("restore: %+v, %v", back, err)
	}
	if s := menuSlug(); s == nil || *s != slug {
		t.Errorf("menu slug after restore = %v", s)
	}

	// Restore of a restore keeps every version.
	for range 2 {
		if err := r.repo.Trash(ctx, e.ID, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := r.repo.Restore(ctx, e.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := versions(); got < wantVersions {
		t.Errorf("versions after trash cycles = %d, want at least %d", got, wantVersions)
	}
	if err := r.repo.Delete(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
}

func TestEntityTrashRepoFreedValues_Integration(t *testing.T) {
	ctx := context.Background()
	r := newTrashRig(t, "trashv")
	a := r.mk("a-" + uuid.NewString()[:8])
	grp := uuid.New()
	key := "key-" + uuid.NewString()
	r.sql(`UPDATE hatamoto_entities SET metadata = metadata || jsonb_build_object('import_key', $2::text),
		translation_group = $3, translation_original = true WHERE id = $1`, a.ID, key, grp)
	if err := r.repo.Trash(ctx, a.ID, nil); err != nil {
		t.Fatal(err)
	}
	if n := r.one(`SELECT count(*) FROM hatamoto_entities WHERE id = $1 AND NOT (metadata ? 'import_key') AND NOT translation_original`, a.ID); n != 1 {
		t.Fatal("import key and original flag were not freed")
	}
	// A new original takes the group: the restore must not take the flag back.
	b := r.mk("b-" + uuid.NewString()[:8])
	r.sql(`UPDATE hatamoto_entities SET translation_group = $2, translation_original = true, locale = 'fr' WHERE id = $1`, b.ID, grp)
	if _, err := r.repo.Restore(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if n := r.one(`SELECT count(*) FROM hatamoto_entities WHERE id = $1 AND metadata->>'import_key' = $2 AND NOT translation_original`, a.ID, key); n != 1 {
		t.Error("import key not restored, or the original flag was taken twice")
	}

	// Trash again with no other original: the flag comes back.
	if err := r.repo.Delete(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	r.sql(`UPDATE hatamoto_entities SET translation_original = true WHERE id = $1`, a.ID)
	if err := r.repo.Trash(ctx, a.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.repo.Restore(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if n := r.one(`SELECT count(*) FROM hatamoto_entities WHERE id = $1 AND translation_original`, a.ID); n != 1 {
		t.Error("original flag not restored")
	}
}

func TestEntityTrashRepoBylines_Integration(t *testing.T) {
	ctx := context.Background()
	db := newIntegrationDB(t)
	repo := NewPostgresEntityRepository(db)
	var personSchema uuid.UUID
	if err := db.Pool().QueryRow(ctx, `SELECT id FROM hatamoto_entity_schemas WHERE slug = $1`, PersonSchemaSlug).Scan(&personSchema); err != nil {
		t.Skipf("no person schema: %v", err)
	}
	r := newTrashRig(t, "trashb")
	slug := "who-" + uuid.NewString()[:8]
	person, err := repo.Create(ctx, nil, &CreateEntityInput{SchemaID: personSchema, Name: slug, Slug: slug, Attributes: jsontext.Value(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.sql(`DELETE FROM hatamoto_entities WHERE id = $1`, person.ID) })
	post := r.mk("post-" + uuid.NewString()[:8])
	r.sql(`UPDATE hatamoto_entities SET byline_person_id = $2 WHERE id = $1`, post.ID, person.ID)
	if err := repo.Trash(ctx, person.ID, nil); err != nil {
		t.Fatal(err)
	}
	if n := r.one(`SELECT count(*) FROM hatamoto_entities WHERE id = $1 AND byline_person_id IS NULL`, post.ID); n != 1 {
		t.Fatal("byline not cleared")
	}
	if _, err := repo.Restore(ctx, person.ID); err != nil {
		t.Fatal(err)
	}
	if n := r.one(`SELECT count(*) FROM hatamoto_entities WHERE id = $1 AND byline_person_id = $2`, post.ID, person.ID); n != 1 {
		t.Fatal("byline not re-attached")
	}
}

func TestEntityTrashRepoHierarchy_Integration(t *testing.T) {
	ctx := context.Background()
	r := newTrashRig(t, "trashh")
	parent := r.mk("p-" + uuid.NewString()[:8])
	child, err := r.repo.Create(ctx, nil, &CreateEntityInput{SchemaID: r.schema.ID, Name: "c", Slug: "c-" + uuid.NewString()[:8], Attributes: jsontext.Value(`{}`), ParentID: &parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.repo.Trash(ctx, parent.ID, nil); !errors.Is(err, ErrHasChildren) {
		t.Fatalf("trash a parent with a live child: %v", err)
	}
	if err := r.repo.Trash(ctx, child.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.repo.Trash(ctx, parent.ID, nil); err != nil {
		t.Fatalf("trash a parent with only trashed children: %v", err)
	}
	if _, err := r.repo.Restore(ctx, child.ID); !errors.Is(err, ErrParentTrashed) {
		t.Fatalf("restore under a trashed parent: %v", err)
	}
	if err := r.repo.Purge(ctx, parent.ID); err != nil {
		t.Fatal(err)
	}
	if n := r.one(`SELECT count(*) FROM hatamoto_entities WHERE id IN ($1, $2)`, parent.ID, child.ID); n != 0 {
		t.Errorf("rows left after purge = %d", n)
	}
	if err := r.repo.Purge(ctx, parent.ID); !errors.Is(err, ErrEntityNotFound) {
		t.Errorf("purge of a gone row: %v", err)
	}
}
