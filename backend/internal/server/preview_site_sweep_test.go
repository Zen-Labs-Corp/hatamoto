package server

import (
	"io"
	"log/slog"
	"testing"

	"hatamoto.dev/core/internal/previewsite"
	"hatamoto.dev/core/internal/worker"
)

func previewSweepTestServer(withScheduler bool) *Server {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &Server{logger: log, previewSites: &previewsite.Store{}}
	if withScheduler {
		s.scheduler = worker.NewScheduler(nil, log)
	}
	return s
}

func TestPreviewSweepJobIsKnown(t *testing.T) {
	for _, j := range knownWorkerJobs {
		if j == previewSweepJob {
			return
		}
	}
	t.Fatalf("knownWorkerJobs missing %q", previewSweepJob)
}

func TestPreviewSweepIsScheduled(t *testing.T) {
	t.Setenv("WORKER_DISABLE_JOBS", "")
	if !previewSweepTestServer(true).schedulePreviewSweep() {
		t.Fatal("sweep not scheduled with the worker on")
	}
}

func TestPreviewSweepHonoursDisableList(t *testing.T) {
	t.Setenv("WORKER_DISABLE_JOBS", "preview_sweep")
	if previewSweepTestServer(true).schedulePreviewSweep() {
		t.Fatal("preview_sweep is disabled but scheduled")
	}
}

func TestPreviewSweepNeedsAScheduler(t *testing.T) {
	t.Setenv("WORKER_DISABLE_JOBS", "")
	if previewSweepTestServer(false).schedulePreviewSweep() {
		t.Fatal("no scheduler, yet the sweep is scheduled")
	}
}
