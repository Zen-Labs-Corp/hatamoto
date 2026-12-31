package branch

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/changeset"
)

// Discard deletes the changes of an open or in-review branch, ends its preview links and records branch.discard.
func (s *Store) Discard(ctx context.Context, id uuid.UUID, by Actor) error {
	b, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	owner := by.ID.String()
	if b.OwnerID != nil {
		owner = b.OwnerID.String()
	}
	repair := false
	err = s.DB.WithTx(ctx, func(tx pgx.Tx) error {
		var status Status
		if err := tx.QueryRow(ctx, `SELECT status FROM hatamoto_branches WHERE id = $1 FOR UPDATE`, id).Scan(&status); err != nil {
			return fmt.Errorf("failed to lock the branch: %w", err)
		}
		switch status {
		case StatusDiscarded:
			repair = true
			return nil
		case StatusMerged:
			return ErrNotOpen
		case StatusInReview:
			if err := s.Engine.ResetBranchReviewTx(ctx, tx, b.ChangesetID, owner); err != nil {
				return err
			}
		}
		now := s.now()
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_branches SET status = 'discarded', discarded_at = $2 WHERE id = $1`, id, now); err != nil {
			return fmt.Errorf("failed to mark the branch discarded: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_preview_sites SET revoked_at = $2 WHERE branch_id = $1 AND revoked_at IS NULL`, id, now); err != nil {
			return fmt.Errorf("failed to end the preview links: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			ActorID: by.ID.String(), Actor: by.Email, ActorKind: audit.KindUser,
			Action: "branch.discard", Target: id.String(),
			Detail: map[string]any{"name": b.Name, "changes": b.Changes},
		})
	})
	if err != nil {
		return err
	}
	if repair {
		// A discard that marked the branch but did not reach the engine: finish only if the changes are still there.
		h, err := s.eng().Header(ctx, b.ChangesetID)
		if err != nil {
			return err
		}
		if h.State != changeset.StateStaged {
			return ErrNotOpen
		}
	}
	if err := s.eng().Discard(ctx, b.ChangesetID); err != nil {
		if errors.Is(err, changeset.ErrNotStaged) {
			if h, herr := s.eng().Header(ctx, b.ChangesetID); herr == nil && h.State == changeset.StatePublished {
				return ErrNotOpen
			}
			return nil
		}
		return err
	}
	return nil
}
