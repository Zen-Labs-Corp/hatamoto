//go:build integration

package changeset

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

// branchCS opens an edit changeset linked from an open branch row and returns its id.
func (f *fixture) branchCS() int64 {
	f.t.Helper()
	cs, err := f.eng.BeginEdit(f.ctx, EditOptions{Requester: "branch-test"})
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.db.Pool().Exec(f.ctx, `INSERT INTO hatamoto_branches (name, changeset_id) VALUES ($1, $2)`, "b-"+uuid.NewString()[:8], cs); err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() {
		_, _ = f.db.Pool().Exec(f.ctx, `DELETE FROM hatamoto_branches WHERE changeset_id = $1`, cs)
	})
	return cs
}

// liveEntity publishes a plain entity and returns its id.
func (f *fixture) liveEntity(slug string) string {
	f.t.Helper()
	cs := f.begin("alpha")
	f.stage(cs, f.entityItem("k-"+slug, slug, "live"))
	f.publish(cs)
	return f.entityID(slug)
}

func (f *fixture) branchEntityItem(id, content string) Item {
	return Item{Kind: KindEntity, Op: OpUpsert, TargetID: id, Payload: raw(map[string]any{"attributes": map[string]any{"content": content}})}
}

func TestBranchStageReplacesItemInPlace(t *testing.T) {
	f := newFixture(t)
	id := f.liveEntity("bs-" + f.tag)
	first := f.entityToken(id)
	cs := f.branchCS()
	by := uuid.New()
	a, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "one"), By: by})
	if err != nil {
		t.Fatal(err)
	}
	if a.Rev != 1 || a.Token() != "1" || a.BaseToken != first {
		t.Fatalf("first save = rev %d base %q, want 1 and %q", a.Rev, a.BaseToken, first)
	}
	// Live moves on between the two saves.
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_entities SET version = version + 1, updated_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	b, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "two"), Token: a.Token(), By: by})
	if err != nil {
		t.Fatal(err)
	}
	if b.Rev != 2 || b.BaseToken != first || b.ID != a.ID {
		t.Fatalf("second save = rev %d base %q id %d, want 2, %q, %d", b.Rev, b.BaseToken, b.ID, first, a.ID)
	}
	items, err := f.eng.BranchItems(f.ctx, cs)
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %d (%v), want 1", len(items), err)
	}
	if n := f.count(`SELECT item_count FROM hatamoto_changesets WHERE id = $1`, cs); n != 1 {
		t.Fatalf("item_count = %d, want 1", n)
	}
	got, err := f.eng.BranchItem(f.ctx, cs, KindEntity, id)
	if err != nil || got == nil || got.Rev != 2 {
		t.Fatalf("BranchItem = %+v (%v)", got, err)
	}
	marks, err := f.eng.BranchMarks(f.ctx, cs, KindEntity)
	if err != nil || marks[id] != "changed" {
		t.Fatalf("marks = %v (%v)", marks, err)
	}
}

func TestBranchStageStaleToken(t *testing.T) {
	f := newFixture(t)
	id := f.liveEntity("bt-" + f.tag)
	cs := f.branchCS()
	by := uuid.New()
	a, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "one"), By: by})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "two"), Token: a.Token(), By: by}); err != nil {
		t.Fatal(err)
	}
	_, err = f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "three"), Token: "1", By: uuid.New()})
	var stale *BranchStaleError
	if !errors.Is(err, ErrBranchStale) || !errors.As(err, &stale) || stale.SavedBy == nil || *stale.SavedBy != by {
		t.Fatalf("err = %v (%+v), want a stale error naming %s", err, stale, by)
	}
	// An item that exists needs a token, and a missing one takes none.
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "x"), By: by}); !errors.Is(err, ErrBranchStale) {
		t.Fatalf("save without a token = %v, want stale", err)
	}
	other := f.liveEntity("bu-" + f.tag)
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(other, "x"), Token: "1", By: by}); !errors.Is(err, ErrBranchStale) {
		t.Fatalf("token for a missing item = %v, want stale", err)
	}
}

func TestBranchStageClosedBranch(t *testing.T) {
	f := newFixture(t)
	id := f.liveEntity("bc-" + f.tag)
	cs := f.branchCS()
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_branches SET status = 'merged', merged_at = now() WHERE changeset_id = $1`, cs); err != nil {
		t.Fatal(err)
	}
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "x"), By: uuid.New()}); !errors.Is(err, ErrBranchClosed) {
		t.Fatalf("err = %v, want ErrBranchClosed", err)
	}
	plain := f.begin("alpha")
	if _, err := f.eng.StageBranch(f.ctx, plain, BranchSave{Item: f.branchEntityItem(id, "x"), By: uuid.New()}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a changeset that is no branch: err = %v, want ErrNotFound", err)
	}
}

func TestBranchStageNewThenDelete(t *testing.T) {
	f := newFixture(t)
	cs := f.branchCS()
	by := uuid.New()
	key := "n-" + f.tag
	a, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.entityItem(key, "bn-"+f.tag, "x"), By: by})
	if err != nil {
		t.Fatal(err)
	}
	if a.BaseToken != "" || a.TargetID != "" || a.Key() != key {
		t.Fatalf("new item = %+v", a)
	}
	marks, _ := f.eng.BranchMarks(f.ctx, cs, KindEntity)
	if marks[key] != "new" {
		t.Fatalf("marks = %v, want new", marks)
	}
	del := Item{Kind: KindEntity, Op: OpDelete, SourceKey: key}
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: del, Token: a.Token(), By: by}); err != nil {
		t.Fatal(err)
	}
	if items, err := f.eng.BranchItems(f.ctx, cs); err != nil || len(items) != 0 {
		t.Fatalf("items = %d (%v), want 0", len(items), err)
	}
	if n := f.count(`SELECT item_count FROM hatamoto_changesets WHERE id = $1`, cs); n != 0 {
		t.Fatalf("item_count = %d, want 0", n)
	}
	if n := f.count(`SELECT payload_bytes FROM hatamoto_changesets WHERE id = $1`, cs); n != 0 {
		t.Fatalf("payload_bytes = %d, want 0", n)
	}
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: del, By: by}); !errors.Is(err, ErrInvalidItem) {
		t.Fatalf("delete of a missing new item = %v, want ErrInvalidItem", err)
	}
}

func TestBranchStageMediaCaptionRefused(t *testing.T) {
	f := newFixture(t)
	cs := f.branchCS()
	it := Item{Kind: KindMedia, Op: OpUpsert, TargetID: uuid.NewString(), Payload: raw(map[string]any{"caption": "c"})}
	// An alt text change is the one media edit a branch takes; a new file is refused.
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: Item{Kind: KindMedia, Op: OpUpsert, SourceKey: "m", Payload: raw(map[string]any{"filename": "x.png"})}, By: uuid.New()}); !errors.Is(err, ErrUnsupportedOp) {
		t.Fatalf("new media = %v, want ErrUnsupportedOp", err)
	}
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: Item{Kind: KindMedia, Op: OpDelete, TargetID: it.TargetID}, By: uuid.New()}); !errors.Is(err, ErrUnsupportedOp) {
		t.Fatalf("media delete = %v, want ErrUnsupportedOp", err)
	}
}
