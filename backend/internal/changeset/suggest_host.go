package changeset

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrSuggestionOpen means the plugin already has an open suggestion on the entry.
var ErrSuggestionOpen = errors.New("changeset: the plugin has an open suggestion on this entry")

// openSuggestionIndex is the unique index that holds one open suggestion per
// plugin and entry.
const openSuggestionIndex = "hatamoto_changeset_items_open_suggestion"

// SuggestOnBehalf stages one suggested edit of plugin on an existing entry in a new
// changeset of its own, in one transaction: a run born finished, a changeset that expires
// TTL from now, and the item. Core does this on the plugin's behalf (ADR 0019 s7). An open
// suggestion of the plugin on the entry is never replaced: ErrSuggestionOpen. Any error
// leaves nothing behind.
func (e *Engine) SuggestOnBehalf(ctx context.Context, plugin string, it Item) (csID int64, err error) {
	if !it.Suggested {
		return 0, fmt.Errorf("%w: only a suggested edit is staged on a plugin's behalf", ErrInvalidItem)
	}
	payload, keys, err := e.checkItem(it)
	if err != nil {
		return 0, err
	}
	err = e.DB.WithTx(ctx, func(tx pgx.Tx) error {
		if err := checkSuggestion(ctx, tx, plugin, it); err != nil {
			return err
		}
		var open bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM hatamoto_changeset_items i JOIN hatamoto_changesets c ON c.id = i.changeset_id
				WHERE i.suggested_by = $1 AND i.target_id = $2 AND i.result IS NULL AND c.state = 'staged')`,
			Origin(plugin), it.TargetID).Scan(&open); err != nil {
			return fmt.Errorf("failed to check for an open suggestion: %w", err)
		}
		if open {
			return ErrSuggestionOpen
		}
		runID := uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO hatamoto_runs (id, plugin, state) VALUES ($1, $2, 'finished')`, runID, plugin); err != nil {
			return fmt.Errorf("failed to create run: %w", err)
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO hatamoto_changesets (run_id, plugin, expires_at) VALUES ($1, $2, $3) RETURNING id`,
			runID, plugin, e.now().Add(TTL)).Scan(&csID); err != nil {
			return fmt.Errorf("failed to create changeset: %w", err)
		}
		return insertItem(ctx, tx, csID, it, Origin(plugin), payload, keys)
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == openSuggestionIndex {
		return 0, ErrSuggestionOpen
	}
	if err != nil {
		return 0, err
	}
	return csID, nil
}

// OpenSuggestion is the staged changeset holding plugin's open suggestion on target and
// when it expires; ok is false when there is none.
func (e *Engine) OpenSuggestion(ctx context.Context, plugin, target string) (csID int64, expires time.Time, ok bool, err error) {
	err = e.DB.Pool().QueryRow(ctx, `
		SELECT c.id, c.expires_at FROM hatamoto_changeset_items i JOIN hatamoto_changesets c ON c.id = i.changeset_id
		WHERE i.suggested_by = $1 AND i.target_id = $2 AND i.result IS NULL AND c.state = 'staged'
		ORDER BY c.id DESC LIMIT 1`, Origin(plugin), target).Scan(&csID, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, time.Time{}, false, nil
	}
	if err != nil {
		return 0, time.Time{}, false, fmt.Errorf("failed to read the open suggestion: %w", err)
	}
	return csID, expires, true, nil
}
