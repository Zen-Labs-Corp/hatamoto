//go:build integration

package branch

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/changeset"
)

// clock makes the store's clock settable.
func (f *mergeFx) clock(at time.Time) { f.s.Now = func() time.Time { return at } }

// mergedBranch merges a branch that edits two live entities and returns it with their ids.
func (f *mergeFx) mergedBranch(name string, at time.Time) (*Branch, [2]string) {
	f.t.Helper()
	f.clock(at)
	var ids [2]string
	b := f.newBranch(name)
	for i := range ids {
		ids[i] = f.liveEntity(fmt.Sprintf("mg-u%d-%s", i, f.slug))
		f.saveEntity(b, ids[i], "merged")
	}
	if _, err := f.s.Merge(f.ctx, b.ID, f.by, nil); err != nil {
		f.t.Fatal(err)
	}
	return b, ids
}

func TestBranchUndoMergeWithinWindow(t *testing.T) {
	f := newMergeFx(t)
	t0 := time.Date(2031, 3, 1, 9, 0, 0, 0, time.UTC)
	b, ids := f.mergedBranch("undo me", t0)
	f.clock(t0.Add(29 * 24 * time.Hour))
	res, err := f.s.Undo(f.ctx, b.ID, f.by, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored != 2 || len(res.Kept) != 0 || res.Kinds["entity"] != 2 || res.Branch.UndoneAt == nil {
		t.Fatalf("result = %+v", res)
	}
	for _, id := range ids {
		if got := f.content(id); got != "live" {
			t.Errorf("content = %q, want live", got)
		}
	}
	if f.audits("branch.undo", b.ID.String()) != 1 {
		t.Error("want one branch.undo row")
	}
	if _, err := f.s.Undo(f.ctx, b.ID, f.by, nil); !errors.Is(err, ErrAlreadyUndone) {
		t.Fatalf("second undo = %v, want ErrAlreadyUndone", err)
	}
}

func TestBranchUndoAfterWindowRefused(t *testing.T) {
	f := newMergeFx(t)
	t0 := time.Date(2031, 3, 1, 9, 0, 0, 0, time.UTC)
	b, ids := f.mergedBranch("too late", t0)
	f.clock(t0.Add(30*24*time.Hour + time.Minute))
	if _, err := f.s.Undo(f.ctx, b.ID, f.by, nil); !errors.Is(err, ErrUndoExpired) {
		t.Fatalf("err = %v, want ErrUndoExpired", err)
	}
	if got := f.content(ids[0]); got != "merged" {
		t.Errorf("content = %q, want unchanged", got)
	}
}

func TestBranchUndoRefusedWithoutItemPermission(t *testing.T) {
	f := newMergeFx(t)
	t0 := time.Date(2031, 3, 1, 9, 0, 0, 0, time.UTC)
	b, ids := f.mergedBranch("no undo", t0)
	deny := func(context.Context, []changeset.BranchItem) error { return fmt.Errorf("%w: pages", ErrItemNotAllowed) }
	if _, err := f.s.Undo(f.ctx, b.ID, f.by, deny); !errors.Is(err, ErrItemNotAllowed) {
		t.Fatalf("err = %v, want ErrItemNotAllowed", err)
	}
	if got := f.content(ids[0]); got != "merged" {
		t.Errorf("content = %q, want unchanged", got)
	}
	if got, _ := f.s.Get(f.ctx, b.ID); got.UndoneAt != nil {
		t.Error("undone_at set")
	}
}

func TestBranchUndoLeavesLiveChanges(t *testing.T) {
	f := newMergeFx(t)
	t0 := time.Date(2031, 3, 1, 9, 0, 0, 0, time.UTC)
	b, ids := f.mergedBranch("partial", t0)
	if kept, total, err := f.s.UndoPreview(f.ctx, b.ID); err != nil || kept != 0 || total != 2 {
		t.Fatalf("preview = %d of %d (%v)", kept, total, err)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE hatamoto_entities SET attributes = '{"content":"edited later"}', version = version + 1, updated_at = now() WHERE id = $1`, ids[1]); err != nil {
		t.Fatal(err)
	}
	if kept, total, err := f.s.UndoPreview(f.ctx, b.ID); err != nil || kept != 1 || total != 2 {
		t.Fatalf("preview = %d of %d (%v), want 1 kept of 2", kept, total, err)
	}
	res, err := f.s.Undo(f.ctx, b.ID, f.by, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored != 1 || len(res.Kept) != 1 {
		t.Fatalf("restored %d kept %d, want 1 and 1", res.Restored, len(res.Kept))
	}
	if f.content(ids[0]) != "live" || f.content(ids[1]) != "edited later" {
		t.Errorf("contents = %q, %q", f.content(ids[0]), f.content(ids[1]))
	}
}

func TestBranchDiscardKeepsAudit(t *testing.T) {
	f := newMergeFx(t)
	b := f.newBranch("throw away")
	for i := range 2 {
		f.saveEntity(b, f.liveEntity(fmt.Sprintf("mg-d%d-%s", i, f.slug)), "draft")
	}
	link := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO hatamoto_preview_sites (id, name, token_hash, expires_at, branch_id) VALUES ($1, 'p', $2, now() + interval '1 day', $3)`,
		link, []byte(link.String()), b.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Discard(f.ctx, b.ID, f.by); err != nil {
		t.Fatal(err)
	}
	if n := f.n(`SELECT count(*) FROM hatamoto_changeset_items WHERE changeset_id = $1`, b.ChangesetID); n != 0 {
		t.Errorf("%d items left", n)
	}
	if f.csState(b) != "discarded" {
		t.Errorf("changeset state = %q", f.csState(b))
	}
	got, err := f.s.Get(f.ctx, b.ID)
	if err != nil || got.Status != StatusDiscarded || got.DiscardedAt == nil {
		t.Fatalf("branch = %+v (%v)", got, err)
	}
	if f.n(`SELECT count(*) FROM hatamoto_preview_sites WHERE id = $1 AND revoked_at IS NOT NULL`, link) != 1 {
		t.Error("preview link not revoked")
	}
	if f.audits("branch.discard", b.ID.String()) != 1 {
		t.Error("want one branch.discard row")
	}
	it := changeset.Item{Kind: changeset.KindMenu, Op: changeset.OpUpsert, SourceKey: "m", Payload: mustJSON(map[string]any{"name": "M", "slug": f.slug})}
	if _, err := f.s.Save(f.ctx, b.ID, changeset.BranchSave{Item: it, By: f.owner}); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("save after discard = %v, want ErrNotOpen", err)
	}
}

func TestBranchDiscardInReview(t *testing.T) {
	f := newMergeFx(t)
	b := f.newBranch("in review")
	f.saveEntity(b, f.liveEntity("mg-v-"+f.slug), "draft")
	stages := `[{"name":"Editors","group":"editors"}]`
	if _, err := f.pool.Exec(f.ctx, `UPDATE hatamoto_changesets SET stages = $2::jsonb WHERE id = $1`, b.ChangesetID, stages); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE hatamoto_branches SET status = 'in_review' WHERE id = $1`, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Discard(f.ctx, b.ID, f.by); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.Get(f.ctx, b.ID); got.Status != StatusDiscarded {
		t.Fatalf("status = %q", got.Status)
	}
	if n := f.n(`SELECT jsonb_array_length(stages) FROM hatamoto_changesets WHERE id = $1`, b.ChangesetID); n != 0 {
		t.Errorf("%d stages left", n)
	}
}
