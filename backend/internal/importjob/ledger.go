package importjob

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/wpimport"
)

// RecordLook records what Pick your look is about to change, so Undo can put it
// back. It writes nothing for a run whose undo state is not ready, and it
// returns an error when a ledger row could not be written: the caller must then
// leave the theme alone.
func (m *Manager) RecordLook(ctx context.Context, id uuid.UUID, entries []wpimport.LedgerEntry) error {
	var state string
	var now time.Time
	if err := m.cfg.Pool.QueryRow(ctx, `SELECT COALESCE(undo_state, ''), now() FROM hatamoto_import_runs WHERE id = $1`, id).Scan(&state, &now); err != nil {
		return fmt.Errorf("failed to read the undo state: %w", err)
	}
	if wpimport.NormalizeUndoState(state) != wpimport.UndoReady {
		return nil
	}
	st := wpimport.NewStore(m.cfg.Pool, "")
	for _, e := range entries {
		e.BeforeAt = now.UTC()
		if err := st.Ledger(ctx, id, e); err != nil {
			return fmt.Errorf("failed to record %s %s: %w", e.Kind, e.Target, err)
		}
	}
	return nil
}
