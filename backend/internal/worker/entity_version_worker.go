package worker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
)

// EntityVersionWorker coalesces identical-consecutive entity versions and keeps
// the newest N per entity (a version that was ever live is kept unless the owner's history cap applies), so hatamoto_entity_versions stays bounded.
type EntityVersionWorker struct {
	repo     entity.EntityRepository
	keep     func(context.Context) (int, error)
	hist     HistoryPruner
	capYears func(context.Context) (*int, error)
	now      func() time.Time
	logger   *slog.Logger
}

// HistoryPruner drops closed history rows that ended before a time (history.Store).
type HistoryPruner interface {
	Prune(ctx context.Context, before time.Time) (int64, error)
}

// SetHistory turns on the owner's history cap: capYears returns nil for
// forever. Without it nothing in the history store is ever deleted.
func (w *EntityVersionWorker) SetHistory(p HistoryPruner, capYears func(context.Context) (*int, error)) {
	w.hist, w.capYears = p, capYears
}

// NewEntityVersionWorker prunes to the number keep returns on each run (the
// owner setting), clamped to the allowed range. A keep error skips the run, so
// an unreadable setting never deletes history. A nil keep means
// entity.VersionKeepDefault.
func NewEntityVersionWorker(repo entity.EntityRepository, keep func(context.Context) (int, error), logger *slog.Logger) *EntityVersionWorker {
	return &EntityVersionWorker{repo: repo, keep: keep, now: time.Now, logger: logger}
}

func (w *EntityVersionWorker) keepNow(ctx context.Context) (int, error) {
	if w.keep == nil {
		return entity.VersionKeepDefault, nil
	}
	n, err := w.keep(ctx)
	if err != nil {
		return 0, err
	}
	return min(max(n, entity.VersionKeepMin), entity.VersionKeepMax), nil
}

func (w *EntityVersionWorker) Run(ctx context.Context) error {
	if w.repo == nil {
		return nil
	}
	keep, err := w.keepNow(ctx)
	if err != nil {
		return fmt.Errorf("read version history limit: %w", err)
	}
	// before is the history cap: zero keeps everything. An unreadable setting
	// skips the run so it never deletes on a guess.
	var before time.Time
	if w.capYears != nil {
		years, err := w.capYears(ctx)
		if err != nil {
			return fmt.Errorf("read history retention: %w", err)
		}
		if years != nil && *years > 0 {
			before = w.now().AddDate(-*years, 0, 0)
		}
	}
	n, err := w.repo.PruneVersions(database.WithSuperadmin(ctx), keep, before)
	if err != nil {
		return fmt.Errorf("prune entity versions: %w", err)
	}
	if n > 0 {
		w.logger.Info("pruned entity versions", slog.Int64("removed", n), slog.Int("keep", keep))
	}
	if w.hist != nil && !before.IsZero() {
		h, err := w.hist.Prune(database.WithSuperadmin(ctx), before)
		if err != nil {
			return fmt.Errorf("prune history: %w", err)
		}
		if h > 0 {
			w.logger.Info("pruned history", slog.Int64("removed", h), slog.Time("before", before))
		}
	}
	return nil
}
