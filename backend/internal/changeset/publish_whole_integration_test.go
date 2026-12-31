//go:build integration

package changeset

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// wholeBranch saves one edit of each of two live entities to a fresh branch changeset and returns it with the entity ids.
func (f *fixture) wholeBranch() (cs int64, a, b string) {
	f.t.Helper()
	a, b = f.liveEntity("pwa-"+f.tag), f.liveEntity("pwb-"+f.tag)
	cs = f.branchCS()
	for _, id := range []string{a, b} {
		if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "branch "+id), By: uuid.New()}); err != nil {
			f.t.Fatal(err)
		}
	}
	return cs, a, b
}

// content reads the live content attribute of an entity.
func (f *fixture) content(id string) string {
	f.t.Helper()
	var c string
	if err := f.db.Pool().QueryRow(f.ctx, `SELECT COALESCE(attributes->>'content', '') FROM hatamoto_entities WHERE id = $1`, id).Scan(&c); err != nil {
		f.t.Fatal(err)
	}
	return c
}

// TestPublishWholeCheckRefuses checks that a refusing item check rolls the publish back and sees every item.
func TestPublishWholeCheckRefuses(t *testing.T) {
	f := newFixture(t)
	cs, a, _ := f.wholeBranch()
	errNo := errors.New("not allowed")
	var seen int
	_, err := f.eng.PublishWhole(f.ctx, cs, func(_ context.Context, items []BranchItem) error {
		seen = len(items)
		return errNo
	}, "", nil)
	if !errors.Is(err, errNo) {
		t.Fatalf("err = %v, want the check's error", err)
	}
	if seen != 2 {
		t.Errorf("check saw %d items, want 2", seen)
	}
	if got := f.content(a); got != "live" {
		t.Errorf("live content = %q, want unchanged", got)
	}
	if s := f.state(cs); s != string(StateStaged) {
		t.Errorf("state = %q, want staged", s)
	}
}

// TestPublishWholeRollsBackOnConflict checks that one moved live row leaves everything unpublished.
func TestPublishWholeRollsBackOnConflict(t *testing.T) {
	f := newFixture(t)
	cs, a, b := f.wholeBranch()
	if _, err := f.db.Pool().Exec(f.ctx, `UPDATE hatamoto_entities SET version = version + 1, updated_at = now() WHERE id = $1`, b); err != nil {
		t.Fatal(err)
	}
	_, err := f.eng.PublishWhole(f.ctx, cs, nil, "", nil)
	if !errors.Is(err, ErrConflictsOpen) {
		t.Fatalf("err = %v, want ErrConflictsOpen", err)
	}
	if got := f.content(a); got != "live" {
		t.Errorf("the other live row = %q, want unchanged", got)
	}
	if s := f.state(cs); s != string(StateStaged) {
		t.Errorf("state = %q, want staged", s)
	}
	if n := f.count(`SELECT count(*) FROM hatamoto_changeset_items WHERE changeset_id = $1 AND result IS NOT NULL`, cs); n != 0 {
		t.Errorf("%d items have a result, want none", n)
	}
	if n := f.auditCount("changeset.edit_publish", changesetTargetForTest(cs)); n != 0 {
		t.Errorf("edit_publish audit rows = %d, want 0", n)
	}
}

// TestPublishWholeAppliesAll checks that without a conflict PublishWhole publishes every item.
func TestPublishWholeAppliesAll(t *testing.T) {
	f := newFixture(t)
	cs, a, b := f.wholeBranch()
	res, err := f.eng.PublishWhole(f.ctx, cs, func(context.Context, []BranchItem) error { return nil }, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 2 || len(res.Conflicts) != 0 {
		t.Errorf("result = %+v, want 2 applied and no conflicts", res)
	}
	if f.content(a) != "branch "+a || f.content(b) != "branch "+b {
		t.Errorf("live rows not updated: %q %q", f.content(a), f.content(b))
	}
	if s := f.state(cs); s != string(StatePublished) {
		t.Errorf("state = %q, want published", s)
	}
}
