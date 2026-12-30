//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/refindex"
)

// newFactsFixture builds a content type with a string content field and a page_doc object.
func newFactsFixture(t *testing.T) *refsFixture {
	t.Helper()
	ctx := context.Background()
	db := newIntegrationDB(t)
	schemas := NewPostgresSchemaRepository(db)
	svc := NewService(schemas, NewPostgresEntityRepository(db), testLogger())
	slug := "facts-" + uuid.NewString()[:8]
	sc, err := schemas.Create(ctx, &CreateSchemaInput{
		Name: slug, Slug: slug,
		Schema: jsontext.Value(`{"type":"object","properties":{"content":{"type":"string"},"page_doc":{"type":"object"}}}`),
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

// embedRows lists "target|path|locale" of the embed rows of one user, sorted.
func (f *refsFixture) embedRows(user uuid.UUID) []string {
	f.t.Helper()
	rows, err := f.db.Pool().Query(f.ctx, `SELECT target_entity_id::text || '|' || field_path || '|' || locale
		FROM hatamoto_entry_refs WHERE user_kind = 'embed' AND user_id = $1 AND user_entity_id::text = $1 ORDER BY 1`, user.String())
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

// expectEmbeds fails unless the user's embed rows equal want.
func (f *refsFixture) expectEmbeds(user uuid.UUID, want ...string) {
	f.t.Helper()
	slices.Sort(want)
	if got := f.embedRows(user); !slices.Equal(got, want) {
		f.t.Fatalf("embed rows of %s = %v, want %v", user, got, want)
	}
}

// Fact embeds are indexed in the save's transaction: drafts, updates, changesets and rebuilds.
func TestFactEmbedsIndex(t *testing.T) {
	f := newFactsFixture(t)
	a, b := uuid.New(), uuid.New()
	span := fmt.Sprintf(`<p>Open <span class=\"hm-fact\" data-fact-entry=\"%s\" data-fact-field=\"hours.friday\"></span></p>`, a)
	node := fmt.Sprintf(`{"id":"n1","t":"fact","p":{"entry":"%s","field":"phone"}}`, b)
	withFacts := jsontext.Value(`{"content":"` + span + `","page_doc":{"v":2,"nodes":[` + node + `]}}`)

	u, err := f.svc.CreateEntity(f.ctx, nil, &CreateEntityInput{
		SchemaID: f.schema.ID, Name: "page", Slug: "page-" + uuid.NewString()[:6], Locale: "en", Attributes: withFacts,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{a.String() + "|hours.friday|en", b.String() + "|phone|en"}
	f.expectEmbeds(u.ID, want...)
	if got := f.targets(u.ID); len(got) != 0 {
		t.Fatalf("entity rows = %v, want none", got)
	}

	none := jsontext.Value(`{"content":"<p>plain</p>","page_doc":{"v":2,"nodes":[]}}`)
	if _, err := f.svc.UpdateEntity(f.ctx, u.ID, nil, &UpdateEntityInput{Attributes: &none}); err != nil {
		t.Fatal(err)
	}
	f.expectEmbeds(u.ID)

	op := TxOp{Schema: f.slug, ID: &u.ID, Attributes: withFacts}
	if err := f.inTx(func(tx pgx.Tx) error {
		if _, err := f.svc.ApplyChangesetTx(f.ctx, tx, op); err != nil {
			return err
		}
		return context.Canceled // roll back
	}); err == nil {
		t.Fatal("want rollback")
	}
	f.expectEmbeds(u.ID)
	if err := f.inTx(func(tx pgx.Tx) error {
		_, err := f.svc.ApplyChangesetTx(f.ctx, tx, op)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.expectEmbeds(u.ID, want...)

	if _, err := f.db.Pool().Exec(f.ctx, `DELETE FROM hatamoto_entry_refs WHERE user_kind = 'embed'`); err != nil {
		t.Fatal(err)
	}
	f.expectEmbeds(u.ID)
	if _, err := refindex.Rebuild(f.ctx, f.db); err != nil {
		t.Fatal(err)
	}
	f.expectEmbeds(u.ID, want...)
}
