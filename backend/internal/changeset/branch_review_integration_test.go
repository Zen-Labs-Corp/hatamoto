//go:build integration

package changeset

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestBranchReviewSetAndReset checks that a branch changeset takes a review, keeps its decisions apart and goes back to none.
func TestBranchReviewSetAndReset(t *testing.T) {
	f := newFixture(t)
	cs, err := f.eng.BeginEdit(f.ctx, EditOptions{Requester: "owner-1"})
	if err != nil {
		t.Fatal(err)
	}
	f.stage(cs, f.entityItem("br-"+f.tag, "br-"+f.tag, "v1"))
	inTx := func(fn func(tx pgx.Tx) error) {
		t.Helper()
		if err := f.db.WithTx(f.ctx, fn); err != nil {
			t.Fatal(err)
		}
	}
	inTx(func(tx pgx.Tx) error {
		return f.eng.SetBranchReviewTx(f.ctx, tx, cs, "editor-1", []StageSpec{{Name: "Review", Group: "reviewers"}})
	})
	got, err := f.eng.BranchReview(f.ctx, cs)
	if err != nil || got.Requester != "editor-1" || len(got.Stages) != 1 || got.Stages[0].Group != "reviewers" || got.Approvals != 0 || got.Rejected {
		t.Fatalf("review = %+v (%v), want requester editor-1 with one stage", got, err)
	}
	if err := f.decide(cs, 0, "third", StageRejected); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.eng.BranchReview(f.ctx, cs); !got.Rejected {
		t.Fatalf("review = %+v, want rejected", got)
	}
	inTx(func(tx pgx.Tx) error { return f.eng.ResetBranchReviewTx(f.ctx, tx, cs, "owner-1") })
	got, err = f.eng.BranchReview(f.ctx, cs)
	if err != nil || got.Requester != "owner-1" || len(got.Stages) != 0 || got.Approvals != 0 || got.Rejected {
		t.Fatalf("review after reset = %+v (%v), want no stages, no decisions, owner", got, err)
	}
	if _, err := f.eng.Publish(f.ctx, cs); err != nil {
		t.Fatalf("publish after reset: %v", err)
	}
}
