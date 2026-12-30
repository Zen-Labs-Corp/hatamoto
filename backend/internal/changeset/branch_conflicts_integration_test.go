//go:build integration

package changeset

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// branchConflictFor returns the conflict of the item with the key, or nil.
func (f *fixture) branchConflictFor(cs int64, key string) *BranchConflict {
	f.t.Helper()
	list, err := f.eng.BranchConflicts(f.ctx, cs)
	if err != nil {
		f.t.Fatal(err)
	}
	for i := range list {
		if list[i].Key == key {
			return &list[i]
		}
	}
	return nil
}

func (f *fixture) hasReason(c *BranchConflict, r ConflictReason) bool {
	return c != nil && slices.Contains(c.Reasons, r)
}

func TestBranchConflictsListedWithoutPublish(t *testing.T) {
	f := newFixture(t)
	id := f.liveEntity("bc-" + f.tag)
	cs := f.branchCS()
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "one"), By: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	if c := f.branchConflictFor(cs, id); c != nil {
		t.Fatalf("fresh item conflicts: %+v", c)
	}
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_entities SET version = version + 1, updated_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	moved := f.entityToken(id)
	c := f.branchConflictFor(cs, id)
	if !f.hasReason(c, ConflictLiveChanged) || len(c.Reasons) != 1 {
		t.Fatalf("conflict = %+v, want live_changed only", c)
	}
	if f.entityToken(id) != moved {
		t.Fatal("the check changed the live row")
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE changeset_id = $1 AND result IS NOT NULL`, cs); n != 0 {
		t.Fatalf("%d items got a result", n)
	}
	if _, err := f.db.Pool().Exec(f.ctx, `DELETE FROM hatamoto_entities WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if c := f.branchConflictFor(cs, id); !f.hasReason(c, ConflictLiveGone) {
		t.Fatalf("conflict = %+v, want live_gone", c)
	}
}

// newEntryItem is a new branch entry of the fixture type.
func (f *fixture) newEntryItem(key, slug, locale string) Item {
	return Item{Kind: KindEntity, Op: OpUpsert, SourceKey: key, Payload: raw(map[string]any{
		"schema": f.schema.Slug, "name": "N " + slug, "slug": slug, "locale": locale, "attributes": map[string]any{"content": "c"}})}
}

func TestBranchURLClashConflict(t *testing.T) {
	f := newFixture(t)
	cs := f.branchCS()
	slug := "studio-" + f.tag
	by := uuid.New()
	for _, k := range []struct{ key, locale string }{{"n-fr", "fr"}, {"n-und", "und"}} {
		if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.newEntryItem(k.key, slug, k.locale), By: by}); err != nil {
			t.Fatal(err)
		}
	}
	if list, err := f.eng.BranchConflicts(f.ctx, cs); err != nil || len(list) != 0 {
		t.Fatalf("before the clash: %v %v", list, err)
	}
	id := f.liveEntity(slug)
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_entities SET locale = 'es' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	// Language-specific rows in different languages may share a slug; und against a language may not.
	if c := f.branchConflictFor(cs, "n-fr"); c != nil {
		t.Fatalf("fr against es conflicts: %+v", c)
	}
	c := f.branchConflictFor(cs, "n-und")
	if !f.hasReason(c, ConflictURLTaken) || c.ClashID != id {
		t.Fatalf("und against es = %+v, want url_taken by %s", c, id)
	}
	// The same language is a clash.
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_entities SET locale = 'fr' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if c := f.branchConflictFor(cs, "n-fr"); !f.hasReason(c, ConflictURLTaken) {
		t.Fatalf("fr against fr = %+v, want url_taken", c)
	}
}

func TestBranchURLClashIgnoresOwnRowAndDeletes(t *testing.T) {
	f := newFixture(t)
	slug := "own-" + f.tag
	id := f.liveEntity(slug)
	cs := f.branchCS()
	item := f.newEntryItem("", slug, "")
	item.SourceKey, item.TargetID = "", id
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: item, By: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	if c := f.branchConflictFor(cs, id); c != nil {
		t.Fatalf("an item keeping its own slug conflicts: %+v", c)
	}
	// A new entry takes the slug of a live entry the branch deletes: no clash.
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: Item{Kind: KindEntity, Op: OpDelete, TargetID: id}, Token: "1", By: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.newEntryItem("n-1", slug, ""), By: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	if c := f.branchConflictFor(cs, "n-1"); c != nil {
		t.Fatalf("a slug freed by a branch delete conflicts: %+v", c)
	}
}

func TestBranchSchemaFingerprintConflict(t *testing.T) {
	f := newFixture(t)
	id := f.liveEntity("fp-" + f.tag)
	cs := f.branchCS()
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "one"), By: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	setSchema := func(doc string) {
		t.Helper()
		if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_entity_schemas SET schema = $2 WHERE slug = $1`, f.schema.Slug, doc); err != nil {
			t.Fatal(err)
		}
	}
	setSchema(`{"type":"object","properties":{"content":{"type":"string","title":"Body"}},"required":["content"]}`)
	if c := f.branchConflictFor(cs, id); c != nil {
		t.Fatalf("a title-only edit conflicts: %+v", c)
	}
	setSchema(`{"type":"object","properties":{"content":{"type":"string"},"extra":{"type":"string"}},"required":["content"]}`)
	if c := f.branchConflictFor(cs, id); !f.hasReason(c, ConflictTypeChanged) {
		t.Fatalf("an added property = %+v, want type_changed", c)
	}
}

func TestBranchConflictsSettingsKey(t *testing.T) {
	theme := "t-" + uuid.NewString()[:8]
	f, _ := settingsFixture(t, theme)
	cs := f.branchCS()
	site, th := "site:company_name", theme+":accent"
	if _, err := f.eng.StageBranch(f.ctx, cs, settingSave(KindSiteSettings, site, `"Renamed"`, "")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.eng.StageBranch(f.ctx, cs, settingSave(KindThemeSettings, th, `"#123456"`, "")); err != nil {
		t.Fatal(err)
	}
	// Runs in the read-only transaction: a locking read of the site row would fail.
	if list, err := f.eng.BranchConflicts(f.ctx, cs); err != nil || len(list) != 0 {
		t.Fatalf("before: %v %v", list, err)
	}
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_site_config SET company_name = $1`, "Moved "+uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	list, err := f.eng.BranchConflicts(f.ctx, cs)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Key != site || !f.hasReason(&list[0], ConflictLiveChanged) {
		t.Fatalf("conflicts = %+v, want only %s live_changed", list, site)
	}
}

// countingTx counts the queries that go through it.
type countingTx struct {
	pgx.Tx
	queries int
}

func (c *countingTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.queries++
	return c.Tx.Query(ctx, sql, args...)
}

func (c *countingTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.queries++
	return c.Tx.QueryRow(ctx, sql, args...)
}

func TestBranchURLClashesIsOneQuery(t *testing.T) {
	f := newFixture(t)
	slug := "many-" + f.tag
	taken := f.liveEntity(slug)
	var items []BranchItem
	for i := 0; i < 30; i++ {
		s := fmt.Sprintf("free-%d-%s", i, f.tag)
		if i == 7 {
			s = slug
		}
		it := f.newEntryItem(fmt.Sprintf("n-%d", i), s, "en")
		items = append(items, BranchItem{ID: int64(i + 1), Kind: it.Kind, Op: it.Op, Payload: it.Payload})
	}
	tx, err := f.db.Pool().Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(f.ctx) //nolint:errcheck // read only
	ct := &countingTx{Tx: tx}
	got, err := urlClashes(f.ctx, ct, items, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ct.queries != 1 {
		t.Errorf("%d queries for 30 items, want 1", ct.queries)
	}
	if len(got) != 1 || got[8] != taken {
		t.Errorf("clashes = %v, want only item 8 clashing with %s", got, taken)
	}
}
