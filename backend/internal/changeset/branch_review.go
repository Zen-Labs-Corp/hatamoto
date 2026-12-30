package changeset

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/jsonx"
)

// BranchReviewRow is the review state of a branch changeset.
type BranchReviewRow struct {
	// Requester is who the changeset names as its requester: the owner, or whoever sent the branch to review.
	Requester string
	// Stages are the review stages; none means the branch is not in review.
	Stages []StageSpec
	// Approvals is how many stages are approved.
	Approvals int
	// Rejected reports whether a stage was rejected.
	Rejected bool
}

// SetBranchReviewTx turns the staged branch changeset csID into one review request by requester with stages,
// in the caller's transaction. Earlier stage decisions are deleted. It returns ErrNotStaged or ErrNotEdit
// like DecideStage, and ErrInvalidEdit for no requester or an unnamed stage.
func (e *Engine) SetBranchReviewTx(ctx context.Context, tx pgx.Tx, csID int64, requester string, stages []StageSpec) error {
	if err := checkEditOptions(EditOptions{Requester: requester, Stages: stages}); err != nil {
		return err
	}
	if stages == nil {
		stages = []StageSpec{}
	}
	raw, err := jsonx.Marshal(stages)
	if err != nil {
		return fmt.Errorf("failed to encode stages: %w", err)
	}
	return writeBranchReview(ctx, tx, csID, requester, raw)
}

// ResetBranchReviewTx ends the review of branch changeset csID in the caller's transaction: no stages, no
// decisions, and owner as the requester again.
func (e *Engine) ResetBranchReviewTx(ctx context.Context, tx pgx.Tx, csID int64, owner string) error {
	return e.SetBranchReviewTx(ctx, tx, csID, owner, nil)
}

// writeBranchReview locks the staged edit changeset csID and replaces its requester and stages, dropping every decision.
func writeBranchReview(ctx context.Context, tx pgx.Tx, csID int64, requester string, stages []byte) error {
	cs, err := lockChangeset(ctx, tx, csID)
	if err != nil {
		return err
	}
	if cs.State != StateStaged {
		return ErrNotStaged
	}
	if cs.Kind != ChangesetEdit {
		return ErrNotEdit
	}
	if _, err := tx.Exec(ctx, `UPDATE hatamoto_changesets SET stages = $2, requested_by = $3 WHERE id = $1`, csID, stages, requester); err != nil {
		return fmt.Errorf("failed to set the branch review: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM hatamoto_changeset_stage_decisions WHERE changeset_id = $1`, csID); err != nil {
		return fmt.Errorf("failed to clear the stage decisions: %w", err)
	}
	return nil
}

// BranchReview reads the requester, stages and decisions of branch changeset csID. It never writes.
func (e *Engine) BranchReview(ctx context.Context, csID int64) (BranchReviewRow, error) {
	var r BranchReviewRow
	var stages []byte
	err := e.DB.Pool().QueryRow(ctx, `
		SELECT c.requested_by, c.stages, COALESCE(d.approvals, 0), COALESCE(d.rejected, false)
		FROM hatamoto_changesets c
		LEFT JOIN LATERAL (
			SELECT count(*) FILTER (WHERE decision = 'approved') AS approvals, bool_or(decision = 'rejected') AS rejected
			FROM hatamoto_changeset_stage_decisions WHERE changeset_id = c.id
		) d ON true
		WHERE c.id = $1 AND c.kind = 'edit'`, csID).Scan(&r.Requester, &stages, &r.Approvals, &r.Rejected)
	if errors.Is(err, pgx.ErrNoRows) {
		return BranchReviewRow{}, ErrNotFound
	}
	if err != nil {
		return BranchReviewRow{}, fmt.Errorf("failed to read the branch review: %w", err)
	}
	if r.Stages, err = decodeStages(stages); err != nil {
		return BranchReviewRow{}, err
	}
	return r, nil
}
