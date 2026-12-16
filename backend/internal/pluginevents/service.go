package pluginevents

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"
)

// Directory tells which loaded plugins subscribe to an event (by its
// "<plugin>.<event>" name).
type Directory interface {
	SubscribersOf(event string) []string
}

// WebhookSink forwards a plugin event to the webhook subscriptions listening
// to it. event is the webhook event name; full is the payload as emitted and
// public the one without personal fields.
type WebhookSink interface {
	EnqueuePlugin(ctx context.Context, event string, full, public json.RawMessage, now time.Time) (int, error)
}

// Service publishes emitted events: it stores them for the subscribers and
// forwards them to webhooks. nil dir, hooks and kick are no-ops.
type Service struct {
	repo  *Repo
	dir   Directory
	hooks WebhookSink
	kick  func()
	log   *slog.Logger
}

// NewService returns a Service. kick wakes the deliverer after a new event.
func NewService(repo *Repo, dir Directory, hooks WebhookSink, kick func(), log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{repo: repo, dir: dir, hooks: hooks, kick: kick, log: log}
}

// Repo returns the repo the service stores into.
func (s *Service) Repo() *Repo { return s.repo }

// Publish stores the event for the loaded subscribers and, the first time the
// event is stored, forwards it to webhooks as "plugin.<name>". A repeat of
// (emitter, key) reports false and does nothing more. A webhook failure is
// logged and never fails the emit.
func (s *Service) Publish(ctx context.Context, e Emitted) (bool, error) {
	var subs []string
	if s.dir != nil {
		subs = s.dir.SubscribersOf(e.Name)
	}
	_, stored, err := s.repo.Publish(ctx, e, subs)
	if err != nil || !stored {
		return false, err
	}
	if s.kick != nil {
		s.kick()
	}
	if s.hooks != nil {
		public := e.Public
		if public == nil {
			public = e.Payload
		}
		if _, err := s.hooks.EnqueuePlugin(ctx, "plugin."+e.Name, e.Payload, public, time.Now()); err != nil {
			s.log.Warn("plugin events: could not queue webhooks", "event", e.Name, "error", err)
		}
	}
	return true, nil
}
