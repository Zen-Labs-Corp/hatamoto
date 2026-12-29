package server

import (
	"context"
	"time"

	"hatamoto.dev/core/internal/refindex"
)

// entryRefsJob is the WORKER_DISABLE_JOBS name of the daily rebuild of the
// "where is this entry used" index. It repairs rows that writers outside the
// save paths (imports, locale conversion, link rewrites) leave stale.
const entryRefsJob = "entry_refs_rebuild"

// scheduleEntryRefsRebuild schedules the rebuild unless there is no database or
// scheduler (HATAMOTO_WORKER=off) or WORKER_DISABLE_JOBS names it. It reports
// whether the job was scheduled. The first run is two minutes after start.
func (s *Server) scheduleEntryRefsRebuild() bool {
	if s.db == nil || s.scheduler == nil || !workerJobEnabled(entryRefsJob) {
		return false
	}
	err := s.scheduler.ScheduleJitter(entryRefsJob, 24*time.Hour, 30*time.Minute, 2*time.Minute, s.rebuildEntryRefs)
	if err != nil {
		s.logger.Error("refs: rebuild job not scheduled", "error", err)
	}
	return err == nil
}

func (s *Server) rebuildEntryRefs(ctx context.Context) error {
	st, err := refindex.Rebuild(ctx, s.db)
	if err == nil && !st.Skipped {
		s.logger.Info("refs: rebuilt", "uses", st.Rows, "entries", st.Entities)
	}
	return err
}
