package server

import (
	"io"
	"log/slog"
	"slices"
	"testing"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/worker"
)

func entryRefsTestServer(withScheduler bool) *Server {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &Server{logger: log, db: &database.DB{}}
	if withScheduler {
		s.scheduler = worker.NewScheduler(nil, log)
	}
	return s
}

func TestEntryRefsJobIsKnown(t *testing.T) {
	if !slices.Contains(knownWorkerJobs, entryRefsJob) {
		t.Fatalf("knownWorkerJobs missing %q", entryRefsJob)
	}
}

func TestEntryRefsRebuildIsScheduled(t *testing.T) {
	t.Setenv("WORKER_DISABLE_JOBS", "")
	if !entryRefsTestServer(true).scheduleEntryRefsRebuild() {
		t.Fatal("rebuild not scheduled with the worker on")
	}
}

func TestEntryRefsRebuildHonoursDisableList(t *testing.T) {
	t.Setenv("WORKER_DISABLE_JOBS", "entry_refs_rebuild")
	if entryRefsTestServer(true).scheduleEntryRefsRebuild() {
		t.Fatal("entry_refs_rebuild is disabled but scheduled")
	}
}

func TestEntryRefsRebuildNeedsAScheduler(t *testing.T) {
	t.Setenv("WORKER_DISABLE_JOBS", "")
	if entryRefsTestServer(false).scheduleEntryRefsRebuild() { // HATAMOTO_WORKER=off
		t.Fatal("no scheduler, yet the rebuild is scheduled")
	}
}
