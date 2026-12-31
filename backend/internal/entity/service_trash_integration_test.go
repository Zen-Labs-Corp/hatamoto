//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/authzctx"
	"hatamoto.dev/core/internal/jsonx"
)

// TestEntityTrashService_Integration covers A1: every delete path moves the entry to Trash,
// keeps its versions and a restore brings it back.
func TestEntityTrashService_Integration(t *testing.T) {
	ctx := context.Background()
	r := newPluginWriteRig(t)
	rig := &trashRig{t: t, repo: NewPostgresEntityRepository(r.db)}
	rig.sql = func(q string, args ...any) {
		t.Helper()
		if _, err := r.db.Pool().Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	rig.one = func(q string, args ...any) (n int) {
		t.Helper()
		if err := r.db.Pool().QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	schemaID, schemaSlug := r.schema(t, "trashsvc", "")
	rig.schema = &EntitySchema{ID: schemaID, Slug: schemaSlug}
	versions := func(id uuid.UUID) int {
		return rig.one(`SELECT count(*) FROM hatamoto_entity_versions WHERE entity_id = $1`, id)
	}
	mk := func(slug string, st EntityStatus) *Entity {
		t.Helper()
		e, err := r.svc.CreateEntity(ctx, nil, &CreateEntityInput{SchemaID: schemaID, Name: slug, Slug: slug, Attributes: jsontext.Value(`{"text":"a"}`)})
		if err != nil {
			t.Fatal(err)
		}
		if st == StatusPublished {
			if e, err = r.svc.UpdateEntityStatus(ctx, e.ID, nil, StatusPublished); err != nil {
				t.Fatal(err)
			}
		}
		return e
	}

	page := mk("page-"+uuid.NewString()[:8], StatusPublished)
	for _, txt := range []string{"b", "c", "d"} {
		attrs := jsontext.Value(`{"text":"` + txt + `"}`)
		if _, err := r.svc.UpdateEntity(ctx, page.ID, nil, &UpdateEntityInput{Attributes: &attrs}); err != nil {
			t.Fatal(err)
		}
	}
	wantVersions := versions(page.ID)
	if wantVersions < 3 {
		t.Fatalf("versions = %d", wantVersions)
	}
	menuID := uuid.New()
	rig.sql(`INSERT INTO hatamoto_menus (id, name, slug) VALUES ($1, 'm', $2)`, menuID, "m-"+menuID.String()[:8])
	t.Cleanup(func() { rig.sql(`DELETE FROM hatamoto_menus WHERE id = $1`, menuID) })
	rig.sql(`INSERT INTO hatamoto_menu_items (menu_id, label, link_type, entity_id) VALUES ($1, 'x', 'entity', $2)`, menuID, page.ID)
	termID := uuid.New()
	rig.sql(`INSERT INTO hatamoto_terms (id, kind, slug, name) VALUES ($1, 'tag', $2, $2)`, termID, "t-"+termID.String()[:8])
	t.Cleanup(func() { rig.sql(`DELETE FROM hatamoto_terms WHERE id = $1`, termID) })
	rig.sql(`INSERT INTO hatamoto_entity_terms (entity_id, term_id) VALUES ($1, $2)`, page.ID, termID)

	// Delete and restore, twice.
	for range 2 {
		before := len(r.sink.kinds())
		if err := r.svc.DeleteEntity(ctx, page.ID); err != nil {
			t.Fatalf("delete: %v", err)
		}
		if _, err := r.svc.GetEntity(ctx, page.ID); !errors.Is(err, ErrEntityNotFound) {
			t.Fatalf("GetEntity after delete: %v", err)
		}
		if got := versions(page.ID); got != wantVersions {
			t.Fatalf("versions after delete = %d, want %d", got, wantVersions)
		}
		if got := r.sink.kinds()[before:]; !slices.Equal(got, []EventKind{EventDeleted}) {
			t.Fatalf("delete events = %v", got)
		}
		before = len(r.sink.kinds())
		back, err := r.svc.RestoreEntity(ctx, page.ID)
		if err != nil || back.Status != StatusPublished || back.Slug != page.Slug {
			t.Fatalf("restore: %+v, %v", back, err)
		}
		if got := versions(page.ID); got != wantVersions {
			t.Fatalf("versions after restore = %d, want %d", got, wantVersions)
		}
		if got := r.sink.kinds()[before:]; !slices.Equal(got, []EventKind{EventCreated, EventPublished}) {
			t.Fatalf("restore events = %v", got)
		}
	}

	// A contributor may restore their own trashed draft; another one may not.
	me, other := uuid.New(), uuid.New()
	for _, u := range []uuid.UUID{me, other} {
		rig.sql(`INSERT INTO hatamoto_users (id, email, name) VALUES ($1, $2, 'u')`, u, u.String()+"@example.test")
		t.Cleanup(func() { rig.sql(`DELETE FROM hatamoto_users WHERE id = $1`, u) })
	}
	as := func(u uuid.UUID) context.Context {
		return authzctx.With(ctx, authz.Subject{UserID: u.String(), Role: "contributor"})
	}
	draft, err := r.svc.CreateEntity(ctx, &me, &CreateEntityInput{SchemaID: schemaID, Name: "d", Slug: "d-" + uuid.NewString()[:8], Attributes: jsontext.Value(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.svc.DeleteEntity(as(me), draft.ID); err != nil {
		t.Fatalf("own draft delete: %v", err)
	}
	if _, err := r.svc.RestoreEntity(as(other), draft.ID); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("other restore: %v", err)
	}
	if err := r.svc.PurgeEntity(as(other), draft.ID); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("other purge: %v", err)
	}
	if _, err := r.svc.RestoreEntity(as(me), draft.ID); err != nil {
		t.Fatalf("own restore: %v", err)
	}

	// Changesets: a delete trashes, an update of the trashed row is not found, a revert restores.
	cs := mk("cs-"+uuid.NewString()[:8], StatusPublished)
	csVersions := versions(cs.ID)
	var res TxResult
	err = r.svc.schemaRepo.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		res, err = r.svc.ApplyChangesetTx(ctx, tx, TxOp{ID: &cs.ID, Delete: true})
		return err
	})
	if err != nil || !res.Deleted {
		t.Fatalf("apply delete: %+v, %v", res, err)
	}
	var snap entitySnapshot
	if err := jsonx.Unmarshal(res.Before, &snap, jsonx.StoredLoose); err != nil || snap.Slug != cs.Slug || snap.Status != string(StatusPublished) {
		t.Fatalf("before = %s (%v)", res.Before, err)
	}
	if st, _ := rig.status(cs.ID); st != "trashed" || versions(cs.ID) != csVersions {
		t.Fatalf("after changeset delete: status %s versions %d", st, versions(cs.ID))
	}
	err = r.svc.schemaRepo.InTx(ctx, func(tx pgx.Tx) error {
		_, err := r.svc.ApplyChangesetTx(ctx, tx, TxOp{ID: &cs.ID, Name: "x"})
		return err
	})
	if !errors.Is(err, ErrEntityNotFound) {
		t.Fatalf("update of a trashed row: %v", err)
	}
	if err := r.svc.schemaRepo.InTx(ctx, func(tx pgx.Tx) error { return r.svc.RestoreChangesetTx(ctx, tx, cs.ID, res.Before) }); err != nil {
		t.Fatalf("restore changeset: %v", err)
	}
	if st, slug := rig.status(cs.ID); st != "published" || slug != cs.Slug || versions(cs.ID) != csVersions {
		t.Fatalf("after changeset revert: %s %s versions %d", st, slug, versions(cs.ID))
	}

	// Plugin delete trashes too.
	pSchema, pSlug := r.schema(t, "trashplug", "fixture")
	pe, err := r.svc.PluginCreate(ctx, "fixture", PluginWrite{Schema: pSlug, Fields: []string{"text"}, Name: "p", Slug: "p1", Attributes: jsontext.Value(`{"text":"x"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.PluginDelete(ctx, "fixture", pSlug, pe.ID); err != nil {
		t.Fatalf("plugin delete: %v", err)
	}
	if st, _ := rig.status(pe.ID); st != "trashed" {
		t.Fatalf("plugin delete left status %s", st)
	}
	if _, err := r.svc.PluginDelete(ctx, "fixture", pSlug, pe.ID); !errors.Is(err, ErrEntityNotFound) {
		t.Fatalf("second plugin delete: %v", err)
	}
	_ = pSchema

	// Purge of a trashed row removes it and its versions, with no second delete event.
	if err := r.svc.DeleteEntity(ctx, page.ID); err != nil {
		t.Fatal(err)
	}
	before := len(r.sink.kinds())
	if err := r.svc.PurgeEntity(ctx, page.ID); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if n := rig.one(`SELECT count(*) FROM hatamoto_entities WHERE id = $1`, page.ID); n != 0 {
		t.Errorf("row left after purge")
	}
	if got := versions(page.ID); got != 0 {
		t.Errorf("versions left after purge = %d", got)
	}
	if got := r.sink.kinds()[before:]; len(got) != 0 {
		t.Errorf("purge of a trashed row emitted %v", got)
	}
}

// TestPurgeTrashedEntityKeepsLiveRow: the Trash purge path must never delete a row that is not in Trash.
func TestPurgeTrashedEntityKeepsLiveRow_Integration(t *testing.T) {
	ctx := context.Background()
	r := newPluginWriteRig(t)
	schemaID, _ := r.schema(t, "trashguard", "")
	slug := "live-" + uuid.NewString()[:8]
	e, err := r.svc.CreateEntity(ctx, nil, &CreateEntityInput{SchemaID: schemaID, Name: slug, Slug: slug, Attributes: jsontext.Value(`{"text":"a"}`)})
	if err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		if err := r.db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_entities WHERE id = $1`, e.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := r.svc.PurgeTrashedEntity(ctx, e.ID); !errors.Is(err, ErrEntityNotFound) {
		t.Fatalf("service purge of a live row = %v, want ErrEntityNotFound", err)
	}
	repo := NewPostgresEntityRepository(r.db)
	if err := repo.PurgeTrashed(ctx, e.ID); !errors.Is(err, ErrEntityNotFound) {
		t.Fatalf("repo purge of a live row = %v, want ErrEntityNotFound", err)
	}
	if count() != 1 {
		t.Fatal("live row was deleted by a Trash purge")
	}
	if err := r.svc.DeleteEntity(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.PurgeTrashedEntity(ctx, e.ID); err != nil {
		t.Fatalf("purge of a trashed row: %v", err)
	}
	if count() != 0 {
		t.Fatal("trashed row left after purge")
	}
}
