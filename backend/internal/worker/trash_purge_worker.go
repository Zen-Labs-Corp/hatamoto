package worker

import (
	"context"
	"fmt"
	"log/slog"

	"hatamoto.dev/core/internal/database"
)

// TrashPurger empties what stayed in Trash past the retention setting.
type TrashPurger interface {
	// PurgeExpired deletes the expired items for good and returns how many went.
	PurgeExpired(ctx context.Context) (int, error)
}

// TrashPurgeWorker deletes for good the entries and media that stayed in Trash longer than the owner's setting.
type TrashPurgeWorker struct {
	trash  TrashPurger
	logger *slog.Logger
}

// NewTrashPurgeWorker purges expired Trash items through t on each run.
func NewTrashPurgeWorker(t TrashPurger, logger *slog.Logger) *TrashPurgeWorker {
	return &TrashPurgeWorker{trash: t, logger: logger}
}

// Run deletes the expired Trash items; it needs no user on ctx.
func (w *TrashPurgeWorker) Run(ctx context.Context) error {
	if w.trash == nil {
		return nil
	}
	n, err := w.trash.PurgeExpired(database.WithSuperadmin(ctx))
	if err != nil {
		return fmt.Errorf("purge trash: %w", err)
	}
	if n > 0 {
		w.logger.Info("purged trash", slog.Int("removed", n))
	}
	return nil
}
