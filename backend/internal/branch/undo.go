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

// Errors of undoing a merge.
var (
	// ErrUndoExpired means the merge is older than UndoWindow.
	ErrUndoExpired = errors.New("the merge can no longer be undone")
	// ErrNotMerged means the branch has not been merged.
	ErrNotMerged = errors.New("branch is not merged")
	// ErrAlreadyUndone means the merge was undone before.
	ErrAlreadyUndone = errors.New("the merge was already undone")
)

// UndoResult is what an undo did: restored items and the ones left because live changed since the merge.
type UndoResult struct {
	Branch   *Branch
	Restored int
	Kept     []changeset.ConflictItem
	// Kinds counts the restored items by kind.
	Kinds map[changeset.Kind]int
}

// Undo reverts the merge of the branch within UndoWindow; changes made on live since the merge are kept and reported.
// check is the caller's item permission check over the branch's items (merged items never change, so it runs
// before Revert, which has no hook).
func (s *Store) Undo(ctx context.Context, id uuid.UUID, by Actor, check changeset.BranchItemCheck) (UndoResult, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return UndoResult{}, err
	}
	if b.Status != StatusMerged {
		return UndoResult{}, ErrNotMerged
	}
	if b.UndoneAt != nil {
		return UndoResult{}, ErrAlreadyUndone
	}
	if !b.CanUndo(s.now()) {
		return UndoResult{}, ErrUndoExpired
	}
	if check != nil {
		items, err := s.Engine.BranchItems(ctx, b.ChangesetID)
		if err != nil {
			return UndoResult{}, err
		}
		if err := check(ctx, items); err != nil {
			return UndoResult{}, err
		}
	}
	res, err := s.eng().Revert(ctx, b.ChangesetID)
	// A changeset that is not published was reverted by an earlier call that did not finish: only mark the branch.
	if err != nil && !errors.Is(err, changeset.ErrNotPublished) {
		return UndoResult{}, err
	}
	kinds := map[changeset.Kind]int{}
	byKind := map[string]int{}
	for _, it := range res.Items {
		kinds[it.Kind]++
		byKind[string(it.Kind)]++
	}
	err = s.DB.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_branches SET undone_at = $2 WHERE id = $1 AND undone_at IS NULL`, b.ID, s.now()); err != nil {
			return fmt.Errorf("failed to mark the merge undone: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			ActorID: by.ID.String(), Actor: by.Email, ActorKind: audit.KindUser,
			Action: "branch.undo", Target: b.ID.String(),
			Detail: map[string]any{"name": b.Name, "changeset": b.ChangesetID, "restored": res.Applied, "kept": len(res.Conflicts), "kinds": byKind},
		})
	})
	if err != nil {
		return UndoResult{}, err
	}
	undone, err := s.Get(ctx, b.ID)
	if err != nil {
		return UndoResult{}, err
	}
	return UndoResult{Branch: undone, Restored: res.Applied, Kept: res.Conflicts, Kinds: kinds}, nil
}

// UndoPreview counts what Undo would keep and restore, without writing.
func (s *Store) UndoPreview(ctx context.Context, id uuid.UUID) (kept, total int, err error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return 0, 0, err
	}
	if b.Status != StatusMerged {
		return 0, 0, ErrNotMerged
	}
	return s.eng().RevertPreview(ctx, b.ChangesetID)
}
