package server

import (
	"context"
	"log/slog"
	"time"
)

// warmStep is one shared-cache load run before the listener accepts.
type warmStep struct {
	name string
	run  func(context.Context) error
}

// warmPublicCaches loads the shared caches the first public requests need (URL snapshot, site
// config) so a burst right after start does not wait on a cold shared load. Bounded by d in
// total; a failure is logged and ignored: the request path loads them as before.
func warmPublicCaches(ctx context.Context, log *slog.Logger, d time.Duration, steps ...warmStep) {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	for _, st := range steps {
		if err := st.run(ctx); err != nil {
			log.Warn("boot cache warm failed", slog.String("step", st.name), slog.String("error", err.Error()))
		}
	}
}

// publicWarmSteps lists the warm steps for the services this server has.
func (s *Server) publicWarmSteps() []warmStep {
	var steps []warmStep
	if s.entityService != nil {
		steps = append(steps, warmStep{"url snapshot", func(ctx context.Context) error {
			_, err := s.entityService.URLRegistry().Snapshot(ctx)
			return err
		}})
	}
	if s.siteConfig != nil {
		steps = append(steps, warmStep{"site config", func(ctx context.Context) error {
			_, err := s.siteConfig.Get(ctx)
			return err
		}})
	}
	return steps
}
