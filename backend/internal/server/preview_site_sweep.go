package server

import (
	"context"
	"time"
)

// previewSweepJob is the WORKER_DISABLE_JOBS name of the hourly preview-site
// cleanup.
const previewSweepJob = "preview_sweep"

// schedulePreviewSweep schedules the hourly cleanup of ended preview sites
// unless there is no store, no scheduler (HATAMOTO_WORKER=off) or
// WORKER_DISABLE_JOBS names it. Ended sites already answer 410 without the
// sweep; it only reclaims rows. It reports whether the job was scheduled.
func (s *Server) schedulePreviewSweep() bool {
	if s.previewSites == nil || s.scheduler == nil || !workerJobEnabled(previewSweepJob) {
		return false
	}
	err := s.scheduler.ScheduleJitter(previewSweepJob, time.Hour, 5*time.Minute, 3*time.Minute, s.sweepPreviewSites)
	if err != nil {
		s.logger.Error("preview: sweep job not scheduled", "error", err)
	}
	return err == nil
}

// sweepPreviewSites deletes preview sites that ended long enough ago.
func (s *Server) sweepPreviewSites(ctx context.Context) error {
	n, err := s.previewSites.Sweep(ctx)
	if n > 0 {
		s.logger.Info("preview: swept ended sites", "count", n)
	}
	return err
}
