package worker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"hatamoto.dev/core/internal/database"
)

// HistoryRetentionWorker applies the owner's history cap (Settings > Backups & recovery >
// Versions): it deletes history states that ended before the cap and the theme versions
// nothing still uses. Nil cap: nothing is deleted. An unreadable cap skips the run.
type HistoryRetentionWorker struct {
	hist     HistoryPruner
	capYears func(context.Context) (*int, error)
	now      func() time.Time
	logger   *slog.Logger
}

// NewHistoryRetentionWorker prunes hist to the cap capYears returns on each run.
func NewHistoryRetentionWorker(hist HistoryPruner, capYears func(context.Context) (*int, error), logger *slog.Logger) *HistoryRetentionWorker {
	return &HistoryRetentionWorker{hist: hist, capYears: capYears, now: time.Now, logger: logger}
}

func (w *HistoryRetentionWorker) Run(ctx context.Context) error {
	if w.hist == nil || w.capYears == nil {
		return nil
	}
	years, err := w.capYears(ctx)
	if err != nil {
		return fmt.Errorf("read history retention: %w", err)
	}
	if years == nil || *years <= 0 {
		return nil
	}
	before := w.now().AddDate(-*years, 0, 0)
	n, err := w.hist.Prune(database.WithSuperadmin(ctx), before)
	if err != nil {
		return fmt.Errorf("prune history: %w", err)
	}
	if n > 0 {
		w.logger.Info("pruned history", slog.Int64("removed", n), slog.Time("before", before))
	}
	return nil
}
