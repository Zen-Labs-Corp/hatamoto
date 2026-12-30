//go:build integration

package changeset

import (
	"testing"

	"github.com/google/uuid"
)

// TestBranchChangesetNotInReviewQueue checks that a branch's changeset is
// invisible to the review queue and to the one-pending-edit rule.
func TestBranchChangesetNotInReviewQueue(t *testing.T) {
	f := newFixture(t)
	id := f.liveEntity("br-" + f.tag)
	stages := []StageSpec{{Name: "Review", Group: "reviewers"}}

	// Control: a normal review edit of another object is listed.
	ctrlTarget := f.liveEntity("rc-" + f.tag)
	ctrlIt := f.branchEntityItem(ctrlTarget, "c")
	ctrl, err := f.eng.SubmitEdit(f.ctx, EditOptions{Requester: "user-c", Stages: stages}, ctrlIt)
	if err != nil {
		t.Fatal(err)
	}

	cs, err := f.eng.BeginEdit(f.ctx, EditOptions{Requester: "branch-owner", Stages: stages})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Pool().Exec(f.ctx, `INSERT INTO hatamoto_branches (name, changeset_id) VALUES ($1, $2)`, "q-"+uuid.NewString()[:8], cs); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.db.Pool().Exec(f.ctx, `DELETE FROM hatamoto_branches WHERE changeset_id = $1`, cs) })
	if _, err := f.eng.StageBranch(f.ctx, cs, BranchSave{Item: f.branchEntityItem(id, "b"), By: uuid.New()}); err != nil {
		t.Fatal(err)
	}

	pending, err := f.eng.PendingStages(f.ctx, 100000)
	if err != nil {
		t.Fatal(err)
	}
	var sawCtrl bool
	for _, p := range pending {
		sawCtrl = sawCtrl || p.ID == ctrl
		if p.ID == cs {
			t.Error("PendingStages lists the branch changeset")
		}
	}
	if !sawCtrl {
		t.Error("PendingStages lost the control edit")
	}
	rows, err := f.eng.ListEdits(f.ctx, EditFilter{TargetID: id}, 100, 0)
	if err != nil || len(rows) != 0 {
		t.Errorf("ListEdits of the branch target = %d rows (%v), want 0", len(rows), err)
	}
	rows, err = f.eng.ListEdits(f.ctx, EditFilter{TargetID: ctrlTarget}, 100, 0)
	if err != nil || len(rows) != 1 || rows[0].ID != ctrl {
		t.Errorf("ListEdits control = %+v (%v), want the control edit", rows, err)
	}
	before := f.count(`SELECT count(*) FROM hatamoto_changesets c WHERE c.kind = 'edit' AND c.state = 'staged'`)
	n, err := f.eng.CountPendingEdits(f.ctx)
	if err != nil || n >= before {
		t.Errorf("CountPendingEdits = %d (%v), want less than the %d staged edits", n, err, before)
	}

	// Another requester may submit a review edit of the same target.
	if _, err := f.eng.SubmitEdit(f.ctx, EditOptions{Requester: "user-other", Stages: stages}, f.branchEntityItem(id, "r")); err != nil {
		t.Errorf("SubmitEdit beside a branch item: %v", err)
	}
}
