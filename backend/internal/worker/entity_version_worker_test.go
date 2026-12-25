package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"hatamoto.dev/core/internal/entity"
)

type keepRecorder struct {
	entity.EntityRepository
	keep   int
	calls  int
	before time.Time
}

func (r *keepRecorder) PruneVersions(_ context.Context, keep int, before time.Time) (int64, error) {
	r.keep = keep
	r.before = before
	r.calls++
	return 0, nil
}

func TestEntityVersionWorkerKeep(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	val := func(n int) func(context.Context) (int, error) {
		return func(context.Context) (int, error) { return n, nil }
	}
	for name, tc := range map[string]struct {
		keep func(context.Context) (int, error)
		want int
	}{
		"setting":   {val(80), 80},
		"too small": {val(3), entity.VersionKeepMin},
		"zero":      {val(0), entity.VersionKeepMin},
		"too large": {val(9000), entity.VersionKeepMax},
		"nil":       {nil, entity.VersionKeepDefault},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &keepRecorder{}
			if err := NewEntityVersionWorker(repo, tc.keep, logger).Run(t.Context()); err != nil {
				t.Fatal(err)
			}
			if repo.keep != tc.want {
				t.Fatalf("prune keep = %d, want %d", repo.keep, tc.want)
			}
		})
	}
}

func TestEntityVersionWorkerSkipsOnReadError(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := &keepRecorder{}
	keep := func(context.Context) (int, error) { return 0, errors.New("boom") }
	if err := NewEntityVersionWorker(repo, keep, logger).Run(t.Context()); err == nil {
		t.Fatal("Run returned nil, want the read error")
	}
	if repo.calls != 0 {
		t.Fatalf("PruneVersions called %d times, want 0", repo.calls)
	}
}

type histRecorder struct {
	calls  int
	before time.Time
}

func (h *histRecorder) Prune(_ context.Context, before time.Time) (int64, error) {
	h.calls++
	h.before = before
	return 0, nil
}

func TestEntityVersionWorkerHistoryCap(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	years := func(n *int, err error) func(context.Context) (*int, error) {
		return func(context.Context) (*int, error) { return n, err }
	}
	one := 1
	run := func(capYears func(context.Context) (*int, error)) (*keepRecorder, *histRecorder, error) {
		repo, hist := &keepRecorder{}, &histRecorder{}
		w := NewEntityVersionWorker(repo, nil, logger)
		w.now = func() time.Time { return now }
		w.SetHistory(hist, capYears)
		return repo, hist, w.Run(t.Context())
	}

	t.Run("no cap", func(t *testing.T) {
		repo, hist, err := run(years(nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		if !repo.before.IsZero() || hist.calls != 0 {
			t.Fatalf("liveBefore=%v history calls=%d, want zero time and no history prune", repo.before, hist.calls)
		}
	})
	t.Run("cap of one year", func(t *testing.T) {
		repo, hist, err := run(years(&one, nil))
		if err != nil {
			t.Fatal(err)
		}
		want := now.AddDate(-1, 0, 0)
		if !repo.before.Equal(want) || hist.calls != 1 || !hist.before.Equal(want) {
			t.Fatalf("liveBefore=%v history=%d/%v, want %v once", repo.before, hist.calls, hist.before, want)
		}
	})
	t.Run("unreadable cap", func(t *testing.T) {
		repo, hist, err := run(years(nil, errors.New("boom")))
		if err == nil {
			t.Fatal("Run returned nil, want the read error")
		}
		if repo.calls != 0 || hist.calls != 0 {
			t.Fatalf("PruneVersions %d, history %d calls, want none", repo.calls, hist.calls)
		}
	})
}
