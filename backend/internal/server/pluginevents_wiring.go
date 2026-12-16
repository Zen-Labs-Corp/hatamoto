package server

import (
	"context"
	"time"

	"hatamoto.dev/core/internal/pluginevents"
)

// Worker job names WORKER_DISABLE_JOBS uses for plugin events.
const (
	pluginEventDeliverJob = "plugin_event_deliver"
	pluginEventPruneJob   = "plugin_event_prune"
)

// setupPluginEvents builds the plugin event service and the deliverer. Events
// are stored even when nothing delivers them (worker off): the rows wait in
// the database queue and a restarted worker resumes them.
func (s *Server) setupPluginEvents() {
	repo := pluginevents.NewRepo(s.db)
	s.pluginEvents = pluginevents.NewService(repo, eventRuntime{s}, eventWebhooks{s}, func() { s.idle.Kick() }, s.logger)
	s.pluginEventDeliverer = pluginevents.NewDeliverer(repo, eventRuntime{s}, s.logger)
}

// schedulePluginEvents puts delivery and pruning on the worker scheduler,
// honouring WORKER_DISABLE_JOBS.
func (s *Server) schedulePluginEvents() {
	if s.pluginEvents == nil || s.scheduler == nil {
		return
	}
	repo := s.pluginEvents.Repo()
	if workerJobEnabled(pluginEventDeliverJob) && !s.demoOn() {
		s.scheduler.OnIdle(pluginEventDeliverJob, repo.NextDue)
		if err := s.scheduler.ScheduleJitter(pluginEventDeliverJob, 10*time.Second, 2*time.Second, 5*time.Second, s.pluginEventDeliverer.Run); err != nil {
			s.logger.Error("plugin events: delivery job not scheduled", "error", err)
		}
	}
	if workerJobEnabled(pluginEventPruneJob) {
		if err := s.scheduler.ScheduleJitter(pluginEventPruneJob, time.Hour, 5*time.Minute, 2*time.Minute, repo.Prune); err != nil {
			s.logger.Error("plugin events: prune job not scheduled", "error", err)
		}
	}
}

// eventRuntime is the plugin runtime as the event queue sees it. It reads
// s.plugins at call time: the runtime is built after the queue, and there is
// none when plugins are off.
type eventRuntime struct{ s *Server }

func (e eventRuntime) SubscribersOf(event string) []string {
	if e.s.plugins == nil {
		return nil
	}
	return e.s.plugins.SubscribersOf(event)
}

func (e eventRuntime) DeliverEvent(ctx context.Context, d pluginevents.Delivery) error {
	if e.s.plugins == nil {
		return pluginevents.ErrSkip
	}
	return e.s.plugins.DeliverEvent(ctx, d)
}

// eventWebhooks forwards a plugin event to the webhook subscriptions. A failure
// is the caller's to log; it never fails the emit.
type eventWebhooks struct{ s *Server }

func (e eventWebhooks) EnqueuePlugin(ctx context.Context, event string, full, public []byte, now time.Time) (int, error) {
	if e.s.webhooks == nil {
		return 0, nil
	}
	n, err := e.s.webhooks.Repo().EnqueuePlugin(ctx, event, full, public, now)
	if err == nil && n > 0 {
		e.s.idle.Kick()
	}
	return n, err
}
