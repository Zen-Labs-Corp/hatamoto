package changeset

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// BranchSave is one save on a branch: the item, the item token the editor last
// saw ("" = no item yet) and who saves.
type BranchSave struct {
	Item  Item
	Token string
	By    uuid.UUID
}

// BranchItem is a staged branch item as the admin reads it.
type BranchItem struct {
	ID        int64
	Kind      Kind
	Op        string
	TargetID  string
	SourceKey string
	BaseToken string
	Payload   jsontext.Value
	Rev       int
	SavedBy   *uuid.UUID
	SavedAt   time.Time
	// SchemaFP is the content type fingerprint an entity item was saved against ("" for other kinds and older items).
	SchemaFP string
	// BasedAt is when the item was first based on live; nil for items saved before it was recorded.
	BasedAt *time.Time
}

// Token is the item token an editor sends back with its next save: the item's
// revision, or "" for an item that does not exist.
func (b BranchItem) Token() string {
	if b.Rev == 0 {
		return ""
	}
	return strconv.Itoa(b.Rev)
}

// Key is TargetID, or SourceKey for an object new on the branch.
func (b BranchItem) Key() string {
	if b.TargetID != "" {
		return b.TargetID
	}
	return b.SourceKey
}

// BranchStaleError names who saved the item last; errors.Is(err, ErrBranchStale).
type BranchStaleError struct {
	SavedBy *uuid.UUID
	SavedAt time.Time
}

// Error describes the stale save.
func (e *BranchStaleError) Error() string { return ErrBranchStale.Error() }

// Is makes errors.Is(err, ErrBranchStale) true.
func (e *BranchStaleError) Is(target error) bool { return target == ErrBranchStale }

// StageBranch saves one item on the branch whose changeset is csID. An object
// has one item: a later save replaces it in place and keeps the BaseToken read
// from the live object at the first save. Nothing live changes.
func (e *Engine) StageBranch(ctx context.Context, csID int64, s BranchSave) (BranchItem, error) {
	it := s.Item
	key := it.TargetID
	if key == "" {
		key = it.SourceKey
	}
	if key == "" {
		return BranchItem{}, fmt.Errorf("%w: an item needs a target or a source key", ErrInvalidItem)
	}
	// A delete of an object new on the branch names it by source key, which checkItem
	// would refuse as a delete without a target; the save below drops the item again.
	checked := it
	if checked.Op == OpDelete && checked.TargetID == "" {
		checked.TargetID = key
	}
	payload, keys, err := e.checkItem(checked)
	if err != nil {
		return BranchItem{}, err
	}
	if it.Suggested {
		return BranchItem{}, fmt.Errorf("%w: a branch takes no suggested edits", ErrInvalidItem)
	}
	var out BranchItem
	err = e.DB.WithTx(ctx, func(tx pgx.Tx) error {
		cs, err := lockOpenBranch(ctx, tx, csID)
		if err != nil {
			return err
		}
		if err := checkBlobKeys(cs.RunID, it); err != nil {
			return err
		}
		if it.Kind == KindMedia && !isAltChange(it) {
			return fmt.Errorf("%w: a branch changes the alt text of media", ErrUnsupportedOp)
		}
		row, exists, err := lockBranchItem(ctx, tx, csID, it.Kind, key)
		if err != nil {
			return err
		}
		if err := staleFor(row, exists, s.Token); err != nil {
			return err
		}
		if !exists {
			if it.Op == OpDelete && it.TargetID == "" {
				return fmt.Errorf("%w: delete needs a target", ErrInvalidItem)
			}
			return e.insertBranchItem(ctx, tx, csID, s, payload, keys, key, cs, &out)
		}
		itemID, oldSize := row.ID, row.Size
		if it.Op == OpDelete && row.IsNew {
			if err := removeBranchItem(ctx, tx, csID, row); err != nil {
				return err
			}
			out = BranchItem{Kind: it.Kind, Op: OpDelete, SourceKey: key}
			return nil
		}
		fp, err := itemFingerprint(ctx, tx, it)
		if err != nil {
			return err
		}
		var size int64
		err = tx.QueryRow(ctx, `
			UPDATE hatamoto_changeset_items
			SET op = $2, payload = $3, blob_keys = $4, branch_rev = COALESCE(branch_rev, 0) + 1, saved_by = $5, saved_at = clock_timestamp(),
				schema_fp = CASE WHEN $6 <> '' THEN $6 ELSE schema_fp END
			WHERE id = $1 RETURNING octet_length(payload::text)`,
			itemID, it.Op, payload, keys, s.By, fp).Scan(&size)
		if err != nil {
			return fmt.Errorf("failed to save the item: %w", err)
		}
		if cs.PayloadBytes-oldSize+size > maxStagedBytes {
			return fmt.Errorf("%w: at most %d items and %d MiB", ErrQuotaExceeded, maxStagedItems, maxStagedBytes>>20)
		}
		if _, err := tx.Exec(ctx, `UPDATE hatamoto_changesets SET payload_bytes = payload_bytes + $2 WHERE id = $1`, csID, size-oldSize); err != nil {
			return fmt.Errorf("failed to count the saved item: %w", err)
		}
		return readBranchItem(ctx, tx, itemID, &out)
	})
	return out, err
}

// branchItemRow is the branch item a save or a drop locked: its id, revision,
// last saver and stored size.
type branchItemRow struct {
	ID      int64
	Rev     int
	SavedBy *uuid.UUID
	SavedAt *time.Time
	Size    int64
	IsNew   bool
}

// lockOpenBranch checks that csID is an open branch and locks its staged changeset.
func lockOpenBranch(ctx context.Context, tx pgx.Tx, csID int64) (changesetRow, error) {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM hatamoto_branches WHERE changeset_id = $1 FOR SHARE`, csID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return changesetRow{}, fmt.Errorf("%w: changeset %d is not a branch", ErrNotFound, csID)
	}
	if err != nil {
		return changesetRow{}, fmt.Errorf("failed to read the branch: %w", err)
	}
	if status != "open" {
		return changesetRow{}, ErrBranchClosed
	}
	cs, err := lockChangeset(ctx, tx, csID)
	if err != nil {
		return changesetRow{}, err
	}
	if cs.State != StateStaged {
		return changesetRow{}, ErrNotStaged
	}
	return cs, nil
}

// lockBranchItem takes the per-object advisory lock and reads the item of kind
// for key FOR UPDATE; ok is false when the branch has none.
func lockBranchItem(ctx context.Context, tx pgx.Tx, csID int64, kind Kind, key string) (row branchItemRow, ok bool, err error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('hatamoto:branch:'||$1||':'||$2||':'||$3))`,
		strconv.FormatInt(csID, 10), string(kind), key); err != nil {
		return row, false, fmt.Errorf("failed to lock the item: %w", err)
	}
	err = tx.QueryRow(ctx, `
		SELECT id, COALESCE(branch_rev, 0), saved_by, saved_at, octet_length(payload::text), target_id IS NULL
		FROM hatamoto_changeset_items
		WHERE changeset_id = $1 AND kind = $2 AND (target_id = $3 OR (target_id IS NULL AND source_key = $3)) FOR UPDATE`,
		csID, string(kind), key).Scan(&row.ID, &row.Rev, &row.SavedBy, &row.SavedAt, &row.Size, &row.IsNew)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, false, nil
	}
	if err != nil {
		return row, false, fmt.Errorf("failed to read the item: %w", err)
	}
	return row, true, nil
}

// staleFor returns the stale error of a save or drop whose token does not match
// the item (an empty token matches no item), or nil.
func staleFor(row branchItemRow, exists bool, token string) error {
	if exists && token != strconv.Itoa(row.Rev) || !exists && token != "" {
		stale := &BranchStaleError{SavedBy: row.SavedBy}
		if row.SavedAt != nil {
			stale.SavedAt = *row.SavedAt
		}
		return stale
	}
	return nil
}

// removeBranchItem deletes a locked item and takes it out of the changeset's counters.
func removeBranchItem(ctx context.Context, tx pgx.Tx, csID int64, row branchItemRow) error {
	if _, err := tx.Exec(ctx, `DELETE FROM hatamoto_changeset_items WHERE id = $1`, row.ID); err != nil {
		return fmt.Errorf("failed to drop the item: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE hatamoto_changesets SET item_count = item_count - 1, payload_bytes = payload_bytes - $2 WHERE id = $1`,
		csID, row.Size); err != nil {
		return fmt.Errorf("failed to count the dropped item: %w", err)
	}
	return nil
}

// DropBranchItem removes the item of kind for key from the branch csID (Reset
// on a field). token is the revision the editor saw. No item is not an error;
// a different revision is a *BranchStaleError.
func (e *Engine) DropBranchItem(ctx context.Context, csID int64, kind Kind, key, token string) error {
	return e.DB.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := lockOpenBranch(ctx, tx, csID); err != nil {
			return err
		}
		row, exists, err := lockBranchItem(ctx, tx, csID, kind, key)
		if err != nil || !exists {
			return err
		}
		if err := staleFor(row, exists, token); err != nil {
			return err
		}
		return removeBranchItem(ctx, tx, csID, row)
	})
}

// insertBranchItem stages the first save of an object on the branch, reading
// the live token as the item's BaseToken (empty for an object new on the branch).
func (e *Engine) insertBranchItem(ctx context.Context, tx pgx.Tx, csID int64, s BranchSave, payload jsontext.Value, keys []string, key string, cs changesetRow, out *BranchItem) error {
	it := s.Item
	if cs.Items >= int64(maxStagedItems) || cs.PayloadBytes+int64(len(payload)) > maxStagedBytes {
		return fmt.Errorf("%w: at most %d items and %d MiB", ErrQuotaExceeded, maxStagedItems, maxStagedBytes>>20)
	}
	it.BaseToken = ""
	if it.TargetID != "" {
		base, err := liveToken(ctx, tx, it.Kind, it.TargetID)
		if err != nil {
			return err
		}
		it.BaseToken = base
	}
	if err := insertItem(ctx, tx, csID, it, "", payload, keys); err != nil {
		return err
	}
	fp, err := itemFingerprint(ctx, tx, it)
	if err != nil {
		return err
	}
	var id int64
	err = tx.QueryRow(ctx, `
		UPDATE hatamoto_changeset_items SET branch_rev = 1, saved_by = $2, saved_at = clock_timestamp(), based_at = clock_timestamp(), schema_fp = NULLIF($3, '')
		WHERE id = (SELECT id FROM hatamoto_changeset_items WHERE changeset_id = $1 ORDER BY seq DESC LIMIT 1) RETURNING id`,
		csID, s.By, fp).Scan(&id)
	if err != nil {
		return fmt.Errorf("failed to mark the saved item: %w", err)
	}
	return readBranchItem(ctx, tx, id, out)
}

// branchItemSelect is the column list and scan order of a BranchItem.
const branchItemSelect = `SELECT id, kind, op, COALESCE(target_id, ''), COALESCE(source_key, ''), COALESCE(base_token, ''),
	payload, COALESCE(branch_rev, 0), saved_by, COALESCE(saved_at, 'epoch'), COALESCE(schema_fp, ''), based_at FROM hatamoto_changeset_items`

// scanBranchItem reads one row of branchItemSelect.
func scanBranchItem(row pgx.Row) (BranchItem, error) {
	var b BranchItem
	var kind string
	var payload []byte
	if err := row.Scan(&b.ID, &kind, &b.Op, &b.TargetID, &b.SourceKey, &b.BaseToken, &payload, &b.Rev, &b.SavedBy, &b.SavedAt, &b.SchemaFP, &b.BasedAt); err != nil {
		return b, err
	}
	b.Kind = Kind(kind)
	b.Payload = jsontext.Value(payload)
	return b, nil
}

// readBranchItem loads the item id into out.
func readBranchItem(ctx context.Context, q rowQuerier, id int64, out *BranchItem) error {
	b, err := scanBranchItem(q.QueryRow(ctx, branchItemSelect+` WHERE id = $1`, id))
	if err != nil {
		return fmt.Errorf("failed to read the saved item: %w", err)
	}
	*out = b
	return nil
}

// BranchItems lists the items of the branch changeset csID in the order they were first saved.
func (e *Engine) BranchItems(ctx context.Context, csID int64) ([]BranchItem, error) {
	rows, err := e.DB.Pool().Query(ctx, branchItemSelect+` WHERE changeset_id = $1 ORDER BY seq`, csID)
	if err != nil {
		return nil, fmt.Errorf("failed to read branch items: %w", err)
	}
	defer rows.Close()
	var out []BranchItem
	for rows.Next() {
		b, err := scanBranchItem(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to read branch items: %w", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// BranchItem returns the branch's item of kind for key (a target id, or a
// source key for an object new on the branch); nil, nil when there is none.
func (e *Engine) BranchItem(ctx context.Context, csID int64, kind Kind, key string) (*BranchItem, error) {
	b, err := scanBranchItem(e.DB.Pool().QueryRow(ctx, branchItemSelect+`
		WHERE changeset_id = $1 AND kind = $2 AND (target_id = $3 OR (target_id IS NULL AND source_key = $3))`,
		csID, string(kind), key))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the branch item: %w", err)
	}
	return &b, nil
}

// BranchMarks maps the key of each branch item of kind to "changed", "new" or
// "deleted", for list pages that mark what the branch touches.
func (e *Engine) BranchMarks(ctx context.Context, csID int64, kind Kind) (map[string]string, error) {
	rows, err := e.DB.Pool().Query(ctx, `
		SELECT COALESCE(target_id, source_key),
		       CASE WHEN op = 'delete' THEN 'deleted' WHEN target_id IS NULL THEN 'new' ELSE 'changed' END
		FROM hatamoto_changeset_items WHERE changeset_id = $1 AND kind = $2`, csID, string(kind))
	if err != nil {
		return nil, fmt.Errorf("failed to read branch marks: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, mark string
		if err := rows.Scan(&k, &mark); err != nil {
			return nil, fmt.Errorf("failed to read branch marks: %w", err)
		}
		out[k] = mark
	}
	return out, rows.Err()
}
