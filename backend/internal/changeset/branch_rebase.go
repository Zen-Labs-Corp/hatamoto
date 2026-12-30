package changeset

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// RebaseBranchItem re-bases the item of kind for key on live as it is now
// (Keep branch): its BaseToken becomes the live token, its fingerprint the
// live type's, BasedAt now, and its revision goes up. The payload stays.
// token is the revision the person saw and seenLive the live token the page compared against; the item is
// re-based only when live still has that token. It is ErrNotFound when there is no
// item, ErrInvalidItem for an object new on the branch, ErrLiveGone when live
// was deleted, ErrLiveMoved when live is no longer at seenLive, and a *BranchStaleError when the item moved.
func (e *Engine) RebaseBranchItem(ctx context.Context, csID int64, kind Kind, key, token, seenLive string, by uuid.UUID) (BranchItem, error) {
	var out BranchItem
	err := e.DB.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := lockOpenBranch(ctx, tx, csID); err != nil {
			return err
		}
		row, ok, err := lockBranchItem(ctx, tx, csID, kind, key)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: no branch item for %q", ErrNotFound, key)
		}
		if err := staleFor(row, ok, token); err != nil {
			return err
		}
		if row.IsNew {
			return fmt.Errorf("%w: an object new on the branch has nothing to re-base", ErrInvalidItem)
		}
		var it BranchItem
		if err := readBranchItem(ctx, tx, row.ID, &it); err != nil {
			return err
		}
		live, err := liveToken(ctx, tx, kind, it.TargetID)
		if err != nil {
			return err
		}
		if live == "" {
			return ErrLiveGone
		}
		if live != seenLive {
			return ErrLiveMoved
		}
		fp, err := itemFingerprint(ctx, tx, Item{Kind: it.Kind, Op: it.Op, TargetID: it.TargetID, Payload: it.Payload})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE hatamoto_changeset_items
			SET base_token = $2, schema_fp = COALESCE(NULLIF($3, ''), schema_fp), based_at = clock_timestamp(),
				branch_rev = COALESCE(branch_rev, 0) + 1, saved_by = $4, saved_at = clock_timestamp()
			WHERE id = $1`, row.ID, live, fp, by); err != nil {
			return fmt.Errorf("failed to re-base the item: %w", err)
		}
		return readBranchItem(ctx, tx, row.ID, &out)
	})
	return out, err
}
