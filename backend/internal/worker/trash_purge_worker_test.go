package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

type trashRecorder struct {
	calls int
	err   error
}

func (r *trashRecorder) PurgeExpired(context.Context) (int, error) {
	r.calls++
	return 2, r.err
}

// The job is registered, runs on demand and reports a purge failure.
func TestTrashPurgeWorker(t *testing.T) {
	t.Setenv("WORKER_DRAIN", "")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	rec := &trashRecorder{}
	s := NewScheduler(nil, logger)
	s.SetTrashPurgeWorker(NewTrashPurgeWorker(rec, logger))
	s.Start(t.Context())
	t.Cleanup(s.Stop)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	run, err := s.RunNow(ctx, "trash_purge")
	if err != nil || run.Err != "" || rec.calls != 1 {
		t.Fatalf("RunNow = %+v, %v, calls %d", run, err, rec.calls)
	}

	failing := NewTrashPurgeWorker(&trashRecorder{err: errors.New("boom")}, logger)
	if err := failing.Run(context.Background()); err == nil {
		t.Fatal("want the purge error")
	}
	if err := NewTrashPurgeWorker(nil, logger).Run(context.Background()); err != nil {
		t.Fatalf("nil trash: %v", err)
	}
}
