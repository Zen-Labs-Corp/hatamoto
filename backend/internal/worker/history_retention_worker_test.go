package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

type failingPruner struct{}

func (failingPruner) Prune(context.Context, time.Time) (int64, error) {
	return 0, errors.New("boom")
}

// The cap runs with the entity_versions job turned off (no EntityVersionWorker registered).
func TestHistoryRetentionRunsWithoutEntityVersions(t *testing.T) {
	t.Setenv("WORKER_DRAIN", "")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	one := 1
	hist := &histRecorder{}
	w := NewHistoryRetentionWorker(hist, func(context.Context) (*int, error) { return &one, nil }, logger)
	s := NewScheduler(nil, logger)
	s.SetHistoryRetentionWorker(w)
	s.Start(t.Context())
	t.Cleanup(s.Stop)

	var ids []string
	for _, j := range s.Jobs() {
		ids = append(ids, j.ID)
	}
	if len(ids) != 1 || ids[0] != "history_retention" {
		t.Fatalf("jobs = %v, want only history_retention", ids)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	run, err := s.RunNow(ctx, "history_retention")
	if err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	if run.Err != "" {
		t.Fatalf("run error: %s", run.Err)
	}
	if hist.calls != 1 {
		t.Fatalf("Prune called %d times, want 1", hist.calls)
	}
	if d := time.Since(hist.before.AddDate(1, 0, 0)); d < 0 || d > time.Minute {
		t.Fatalf("Prune before = %v, want about one year ago", hist.before)
	}
}

func TestHistoryRetentionWorkerCap(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	years := func(n *int, err error) func(context.Context) (*int, error) {
		return func(context.Context) (*int, error) { return n, err }
	}
	one := 1

	t.Run("nil cap deletes nothing", func(t *testing.T) {
		hist := &histRecorder{}
		w := NewHistoryRetentionWorker(hist, years(nil, nil), logger)
		if err := w.Run(context.Background()); err != nil || hist.calls != 0 {
			t.Fatalf("err = %v, calls = %d, want nil and 0", err, hist.calls)
		}
	})
	t.Run("cap prunes once", func(t *testing.T) {
		hist := &histRecorder{}
		w := NewHistoryRetentionWorker(hist, years(&one, nil), logger)
		w.now = func() time.Time { return now }
		if err := w.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		if want := now.AddDate(-1, 0, 0); hist.calls != 1 || !hist.before.Equal(want) {
			t.Fatalf("calls = %d, before = %v, want 1 and %v", hist.calls, hist.before, want)
		}
	})
	t.Run("unreadable cap deletes nothing", func(t *testing.T) {
		hist := &histRecorder{}
		w := NewHistoryRetentionWorker(hist, years(nil, errors.New("down")), logger)
		if err := w.Run(context.Background()); err == nil || hist.calls != 0 {
			t.Fatalf("err = %v, calls = %d, want an error and 0", err, hist.calls)
		}
	})
	t.Run("prune error is returned", func(t *testing.T) {
		w := NewHistoryRetentionWorker(failingPruner{}, years(&one, nil), logger)
		if err := w.Run(context.Background()); err == nil {
			t.Fatal("Run returned nil, want the prune error")
		}
	})
}
