//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type refsFixture struct {
	*csFixture
	slug string
}

func newRefsFixture(t *testing.T) *refsFixture {
	t.Helper()
	ctx := context.Background()
	db := newIntegrationDB(t)
	schemas := NewPostgresSchemaRepository(db)
	svc := NewService(schemas, NewPostgresEntityRepository(db), testLogger())
	slug := "refs-" + uuid.NewString()[:8]
	sc, err := schemas.Create(ctx, &CreateSchemaInput{
		Name: slug, Slug: slug,
		Schema: jsontext.Value(fmt.Sprintf(`{"type":"object","properties":{"related":{"type":"array","items":{"type":"string"},"x-entity-schema":%q}}}`, slug)),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(ctx, `DELETE FROM hatamoto_entities WHERE schema_id = $1`, sc.ID)
		_ = schemas.Delete(ctx, sc.ID)
	})
	return &refsFixture{csFixture: &csFixture{t: t, ctx: ctx, db: db, svc: svc, schema: sc}, slug: slug}
}

func (f *refsFixture) attrs(targets ...uuid.UUID) jsontext.Value {
	ids := make([]string, len(targets))
	for i, id := range targets {
		ids[i] = `"` + id.String() + `"`
	}
	return jsontext.Value(`{"related":[` + strings.Join(ids, ",") + `]}`)
}

func (f *refsFixture) create(name string, targets ...uuid.UUID) *Entity {
	f.t.Helper()
	e, err := f.svc.CreateEntity(f.ctx, nil, &CreateEntityInput{
		SchemaID: f.schema.ID, Name: name, Slug: name + "-" + uuid.NewString()[:6], Locale: "en", Attributes: f.attrs(targets...),
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return e
}

// targets returns the target ids indexed for one using entity, as strings, sorted.
func (f *refsFixture) targets(user uuid.UUID) []string {
	f.t.Helper()
	rows, err := f.db.Pool().Query(f.ctx, `SELECT target_entity_id::text FROM hatamoto_entry_refs
		WHERE user_kind = 'entity' AND user_id = $1 AND field_path = 'related' ORDER BY 1`, user.String())
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func (f *refsFixture) expect(user uuid.UUID, want ...uuid.UUID) {
	f.t.Helper()
	w := make([]string, len(want))
	for i, id := range want {
		w[i] = id.String()
	}
	slices.Sort(w)
	if got := f.targets(user); !slices.Equal(got, w) {
		f.t.Fatalf("refs of %s = %v, want %v", user, got, w)
	}
}

func TestEntryRefs_SavePaths(t *testing.T) {
	f := newRefsFixture(t)
	a, b := f.create("target-a"), f.create("target-b")
	u := f.create("user", a.ID)
	f.expect(u.ID, a.ID) // a draft user is indexed

	attrs := f.attrs(b.ID)
	if _, err := f.svc.UpdateEntity(f.ctx, u.ID, nil, &UpdateEntityInput{Attributes: &attrs}); err != nil {
		t.Fatal(err)
	}
	f.expect(u.ID, b.ID)

	op := TxOp{Schema: f.slug, ID: &u.ID, Attributes: f.attrs(a.ID)}
	if err := f.inTx(func(tx pgx.Tx) error {
		_, err := f.svc.ApplyChangesetTx(f.ctx, tx, op)
		if err != nil {
			return err
		}
		return context.Canceled // roll back
	}); err == nil {
		t.Fatal("want rollback")
	}
	f.expect(u.ID, b.ID)

	var res TxResult
	if err := f.inTx(func(tx pgx.Tx) (err error) {
		res, err = f.svc.ApplyChangesetTx(f.ctx, tx, op)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.expect(u.ID, a.ID)

	if err := f.inTx(func(tx pgx.Tx) error { return f.svc.RestoreChangesetTx(f.ctx, tx, u.ID, res.Before) }); err != nil {
		t.Fatal(err)
	}
	f.expect(u.ID, b.ID)

	// Deleting a target keeps the users' rows; deleting a user removes its rows.
	v := f.create("other-user", b.ID)
	if err := f.svc.DeleteEntity(f.ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	f.expect(v.ID, b.ID)
	if err := f.svc.DeleteEntity(f.ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	f.expect(u.ID)
}

// An import indexes the uses it writes (create and re-run); a dry run leaves nothing.
func TestEntryRefs_Import(t *testing.T) {
	f := newRefsFixture(t)
	a, b := f.create("target-a"), f.create("target-b")
	key := "refs-import-" + uuid.NewString()[:8]
	t.Cleanup(func() {
		_, _ = f.db.Pool().Exec(f.ctx, `DELETE FROM hatamoto_entities WHERE metadata->>'import_key' = $1`, key)
	})
	item := func(targets ...uuid.UUID) ImportItem {
		return ImportItem{Key: key, SchemaSlug: f.slug, Name: "imported", Slug: key, Attributes: f.attrs(targets...)}
	}
	userID := func() uuid.UUID {
		var id uuid.UUID
		if err := f.db.Pool().QueryRow(f.ctx, `SELECT id FROM hatamoto_entities WHERE metadata->>'import_key' = $1`, key).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}

	res, err := f.svc.Import(f.ctx, nil, ImportBatch{Source: "test", Items: []ImportItem{item(a.ID)}})
	if err != nil || res.Items[0].Err != nil {
		t.Fatalf("import: %v %+v", err, res)
	}
	u := userID()
	f.expect(u, a.ID)

	res, err = f.svc.Import(f.ctx, nil, ImportBatch{Source: "test", Items: []ImportItem{item(b.ID)}})
	if err != nil || res.Items[0].Err != nil {
		t.Fatalf("re-import: %v %+v", err, res)
	}
	f.expect(u, b.ID)

	if _, err = f.svc.Import(f.ctx, nil, ImportBatch{Source: "test", DryRun: true, Items: []ImportItem{item(a.ID)}}); err != nil {
		t.Fatal(err)
	}
	f.expect(u, b.ID)
}
