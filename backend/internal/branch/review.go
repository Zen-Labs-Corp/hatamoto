package branch

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/changeset"
)

// Errors of reviewing a branch.
var (
	// ErrReviewStale means live changed after the branch was sent for review.
	ErrReviewStale = errors.New("live changed after this branch was sent for review")
	// ErrReviewNotNeeded means nothing in the branch needs review.
	ErrReviewNotNeeded = errors.New("nothing in this branch needs review")
	// ErrNotDecider means the signed-in person may not decide the current review stage.
	ErrNotDecider = errors.New("you cannot decide this stage")
	// ErrOwnChanges means the approver owns the branch or saved a change in it, so someone else must approve.
	ErrOwnChanges = errors.New("you made changes in this branch, so someone else must approve it")
	// ErrNotInReview means the branch is not waiting for review.
	ErrNotInReview = errors.New("branch is not in review")
	// ErrCommentNeeded means sending a branch back needs a comment.
	ErrCommentNeeded = errors.New("a comment is needed to send a branch back")
)

// ApproveResult says whether stages remain or the branch merged.
type ApproveResult struct {
	// Pending is true when another stage still has to approve; Merge is then empty.
	Pending bool
	Merge   MergeResult
}

// HasOwnChanges is true when who owns b or saved one of its items: the four-eyes rule keeps them from approving it.
func HasOwnChanges(b *Branch, items []changeset.BranchItem, who uuid.UUID) bool {
	if b.OwnerID != nil && *b.OwnerID == who {
		return true
	}
	for _, it := range items {
		if it.SavedBy != nil && *it.SavedBy == who {
			return true
		}
	}
	return false
}

// ReviewPlan is the chain a merge by the signed-in person would need now; nil when it merges directly.
func (s *Store) ReviewPlan(ctx context.Context, id uuid.UUID) ([]changeset.StageSpec, error) {
	if s.Review == nil {
		return nil, nil
	}
	items, err := s.Items(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.Review.Stages(ctx, items)
}

// ReviewGated is how many entity items of the branch need review for the signed-in person now.
func (s *Store) ReviewGated(ctx context.Context, id uuid.UUID) (int, error) {
	if s.Review == nil {
		return 0, nil
	}
	items, err := s.Items(ctx, id)
	if err != nil {
		return 0, err
	}
	return s.Review.Gated(ctx, items)
}

// ReviewState is the requester, stages and decisions of a branch's review (Engine.BranchReview on its changeset).
func (s *Store) ReviewState(ctx context.Context, id uuid.UUID) (changeset.BranchReviewRow, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return changeset.BranchReviewRow{}, err
	}
	return s.eng().BranchReview(ctx, b.ChangesetID)
}

// SendForReview sends an open branch to review as one request, with the chain its entity changes need.
func (s *Store) SendForReview(ctx context.Context, id uuid.UUID, by Actor) (*Branch, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if b.Status != StatusOpen {
		return nil, ErrNotOpen
	}
	n, err := s.openConflicts(ctx, b.ChangesetID)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, fmt.Errorf("%w: %d", ErrConflictsOpen, n)
	}
	if s.Review == nil {
		return nil, ErrReviewNotNeeded
	}
	items, err := s.Engine.BranchItems(ctx, b.ChangesetID)
	if err != nil {
		return nil, err
	}
	stages, err := s.Review.Stages(ctx, items)
	if err != nil {
		return nil, err
	}
	if len(stages) == 0 {
		return nil, ErrReviewNotNeeded
	}
	names := make([]string, len(stages))
	for i, st := range stages {
		names[i] = st.Name
	}
	err = s.DB.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockStatus(ctx, tx, id, StatusOpen); err != nil {
			return err
		}
		if err := s.Engine.SetBranchReviewTx(ctx, tx, b.ChangesetID, by.ID.String(), stages); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_branches SET status = 'in_review', review_requested_by = $2, review_requested_at = $3, review_note = NULL WHERE id = $1`,
			id, by.ID, s.now()); err != nil {
			return fmt.Errorf("failed to mark the branch in review: %w", err)
		}
		return s.record(ctx, tx, by, "branch.review_request", b, map[string]any{"stages": names, "changes": b.Changes})
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// Approve records the signed-in reviewer's approval of the current stage and merges the branch when every
// stage is approved. The requester, the branch owner and anyone who saved an item cannot approve it. check is the caller's item permission
// check; it runs only when this approval is the last stage (it merges).
func (s *Store) Approve(ctx context.Context, id uuid.UUID, by Actor, comment string, check changeset.BranchItemCheck) (ApproveResult, error) {
	b, items, rv, err := s.reviewTarget(ctx, id, by)
	if err != nil {
		return ApproveResult{}, err
	}
	if HasOwnChanges(b, items, by.ID) {
		return ApproveResult{}, ErrOwnChanges
	}
	stage := rv.Approvals
	// Every stage approved and the branch still in review: an earlier merge failed after the last decision.
	last := stage >= len(rv.Stages)-1
	if err := s.mayDecide(ctx, rv, min(stage, len(rv.Stages)-1), items); err != nil {
		return ApproveResult{}, err
	}
	n, err := s.openConflicts(ctx, b.ChangesetID)
	if err != nil {
		return ApproveResult{}, err
	}
	if n > 0 {
		return ApproveResult{}, ErrReviewStale
	}
	if last && check != nil {
		if err := check(ctx, items); err != nil {
			return ApproveResult{}, err
		}
	}
	if stage < len(rv.Stages) {
		d := changeset.StageDecision{Stage: stage, Reviewer: by.ID.String(), Decision: changeset.StageApproved, Comment: strings.TrimSpace(comment)}
		if err := s.eng().DecideStage(ctx, b.ChangesetID, d); err != nil {
			if errors.Is(err, changeset.ErrStageOrder) || errors.Is(err, changeset.ErrNotStaged) {
				// Another request decided this stage first, as when Approve is double clicked.
				if cur, gerr := s.Get(ctx, id); gerr == nil {
					if cur.Status == StatusMerged {
						return ApproveResult{Merge: MergeResult{Branch: cur, Already: true}}, nil
					}
					if cur.Status == StatusInReview && errors.Is(err, changeset.ErrStageOrder) {
						return ApproveResult{Pending: true}, nil
					}
				}
				return ApproveResult{}, ErrNotInReview
			}
			return ApproveResult{}, err
		}
	}
	if !last {
		return ApproveResult{Pending: true}, nil
	}
	m, err := s.mergeCore(ctx, b, items, by, rv.Requester, check)
	return ApproveResult{Merge: m}, err
}

// SendBack rejects the request with a comment and reopens the branch for its owner.
func (s *Store) SendBack(ctx context.Context, id uuid.UUID, by Actor, comment string) error {
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return ErrCommentNeeded
	}
	b, items, rv, err := s.reviewTarget(ctx, id, by)
	if err != nil {
		return err
	}
	stage := rv.Approvals
	if stage < len(rv.Stages) {
		if err := s.mayDecide(ctx, rv, stage, items); err != nil {
			return err
		}
		d := changeset.StageDecision{Stage: stage, Reviewer: by.ID.String(), Decision: changeset.StageRejected, Comment: comment}
		if err := s.eng().DecideStage(ctx, b.ChangesetID, d); err != nil {
			return err
		}
	}
	return s.reopen(ctx, b, by, "branch.review_send_back", comment, map[string]any{"comment": comment})
}

// Withdraw takes the request back and reopens the branch; who may withdraw is the caller's check.
func (s *Store) Withdraw(ctx context.Context, id uuid.UUID, by Actor) error {
	b, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if b.Status != StatusInReview {
		return ErrNotInReview
	}
	return s.reopen(ctx, b, by, "branch.review_withdraw", "", nil)
}

// reviewTarget loads the in-review branch, its items and its review, and refuses the requester and a rejected review.
// A rejected review is only reachable when a send back stopped half way: SendBack then reopens the branch.
func (s *Store) reviewTarget(ctx context.Context, id uuid.UUID, by Actor) (*Branch, []changeset.BranchItem, changeset.BranchReviewRow, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return nil, nil, changeset.BranchReviewRow{}, err
	}
	if b.Status != StatusInReview {
		return nil, nil, changeset.BranchReviewRow{}, ErrNotInReview
	}
	rv, err := s.eng().BranchReview(ctx, b.ChangesetID)
	if err != nil {
		return nil, nil, rv, err
	}
	if by.ID.String() == rv.Requester {
		return nil, nil, rv, changeset.ErrSelfDecision
	}
	if rv.Rejected {
		return nil, nil, rv, changeset.ErrStageRejected
	}
	items, err := s.Engine.BranchItems(ctx, b.ChangesetID)
	if err != nil {
		return nil, nil, rv, err
	}
	return b, items, rv, nil
}

// mayDecide asks the reviewer hook whether the signed-in person may decide the stage.
func (s *Store) mayDecide(ctx context.Context, rv changeset.BranchReviewRow, stage int, items []changeset.BranchItem) error {
	if s.Review == nil || stage < 0 {
		return ErrReviewNotNeeded
	}
	return s.Review.MayDecide(ctx, rv.Stages[stage].Group, items)
}

// reopen ends the review of b and makes it open again, with note as the review note.
func (s *Store) reopen(ctx context.Context, b *Branch, by Actor, action, note string, extra map[string]any) error {
	owner := by.ID.String()
	if b.OwnerID != nil {
		owner = b.OwnerID.String()
	}
	return s.DB.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockStatus(ctx, tx, b.ID, StatusInReview); err != nil {
			return err
		}
		if err := s.Engine.ResetBranchReviewTx(ctx, tx, b.ChangesetID, owner); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE hatamoto_branches SET status = 'open', review_note = NULLIF($2, '') WHERE id = $1`, b.ID, note)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrNameTaken
		}
		if err != nil {
			return fmt.Errorf("failed to reopen the branch: %w", err)
		}
		return s.record(ctx, tx, by, action, b, extra)
	})
}

// lockStatus locks the branch row and returns ErrNotOpen or ErrNotInReview unless it has status want.
func lockStatus(ctx context.Context, tx pgx.Tx, id uuid.UUID, want Status) error {
	var got Status
	if err := tx.QueryRow(ctx, `SELECT status FROM hatamoto_branches WHERE id = $1 FOR UPDATE`, id).Scan(&got); err != nil {
		return fmt.Errorf("failed to lock the branch: %w", err)
	}
	switch {
	case got == want:
		return nil
	case want == StatusInReview:
		return ErrNotInReview
	}
	return ErrNotOpen
}

// record writes a branch audit row by by in tx, with the branch name and changeset added to detail.
func (s *Store) record(ctx context.Context, tx pgx.Tx, by Actor, action string, b *Branch, detail map[string]any) error {
	d := map[string]any{"name": b.Name, "changeset": b.ChangesetID}
	for k, v := range detail {
		d[k] = v
	}
	return audit.Record(ctx, tx, audit.Event{
		ActorID: by.ID.String(), Actor: by.Email, ActorKind: audit.KindUser,
		Action: action, Target: b.ID.String(), Detail: d,
	})
}
