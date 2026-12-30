//go:build integration

package changeset

import (
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
)

func TestBranchItemRecordsBasis(t *testing.T) {
	f := newFixture(t)
	id := f.liveEntity("basis-" + f.tag)
	var schemaDoc []byte
	if err := f.db.Pool().QueryRow(f.ctx, `SELECT schema FROM hatamoto_entity_schemas WHERE slug = $1`, f.schema.Slug).Scan(&schemaDoc); err != nil {
		t.Fatal(err)
	}
	want, err := entity.SchemaFingerprint(f.schema.Slug, schemaDoc)
	if err != nil {
		t.Fatal(err)
	}
	cs := f.branchCS()
	by := uuid.New()
	a, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "one"), By: by})
	if err != nil {
		t.Fatal(err)
	}
	if a.SchemaFP != want || a.BasedAt == nil {
		t.Fatalf("first save = fp %q based %v, want %q and a time", a.SchemaFP, a.BasedAt, want)
	}
	// A later save keeps the basis time and the base token.
	b, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "two"), Token: a.Token(), By: by})
	if err != nil {
		t.Fatal(err)
	}
	if b.BasedAt == nil || !b.BasedAt.Equal(*a.BasedAt) || b.BaseToken != a.BaseToken || b.SchemaFP != want {
		t.Fatalf("second save = %+v, want the basis of the first", b)
	}

	// A menu item has no fingerprint but has a basis time.
	live := f.begin("alpha")
	f.stage(live, Item{Kind: KindMenu, Op: OpUpsert, SourceKey: "bm-" + f.tag, Payload: raw(map[string]any{"name": "M", "slug": f.tag + "-bm"})})
	f.publish(live)
	var menuID string
	if err := f.db.Pool().QueryRow(f.ctx, `SELECT id::text FROM `+originTables[KindMenu]+` WHERE slug = $1`, f.tag+"-bm").Scan(&menuID); err != nil {
		t.Fatal(err)
	}
	m, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: Item{Kind: KindMenu, Op: OpUpsert, TargetID: menuID,
		Payload: raw(map[string]any{"name": "M2", "slug": f.tag + "-bm"})}, By: by})
	if err != nil {
		t.Fatal(err)
	}
	if m.SchemaFP != "" || m.BasedAt == nil {
		t.Fatalf("menu item = fp %q based %v, want no fingerprint and a time", m.SchemaFP, m.BasedAt)
	}
}

func TestBranchItemSinceFallsBack(t *testing.T) {
	f := newFixture(t)
	id := f.liveEntity("since-" + f.tag)
	cs := f.branchCS()
	a, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "one"), By: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_changeset_items SET based_at = NULL, schema_fp = NULL WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	var got BranchItem
	if err := readBranchItem(f.ctx, f.db.Pool(), a.ID, &got); err != nil {
		t.Fatal(err)
	}
	_, tok, err := parseEntityToken(a.BaseToken)
	if err != nil || tok == nil {
		t.Fatalf("token %q: %v", a.BaseToken, err)
	}
	if got.BasedAt != nil || got.SchemaFP != "" || !got.Since().Equal(*tok) {
		t.Fatalf("older item: based %v fp %q since %v, want the token time %v", got.BasedAt, got.SchemaFP, got.Since(), tok)
	}
}
