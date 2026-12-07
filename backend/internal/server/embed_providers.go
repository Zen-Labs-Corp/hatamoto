package server

import (
	"context"
	"log/slog"
	"time"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/siteconfig"
)

// applyEmbedProviders feeds the stored Settings > Embeds list to the
// sanitiser. A save in another process reaches this one through the reload
// ticker; site config is cached for 60 s, so the read is cheap.
func applyEmbedProviders(ctx context.Context, get func(context.Context) (*siteconfig.Config, error), log *slog.Logger) {
	cfg, err := get(ctx)
	if err != nil || cfg == nil {
		log.Warn("embed providers: site config unavailable", "err", err)
		return
	}
	entity.SetEmbedProviders(siteconfig.ParseEmbedProviders(cfg.ThemeExtra))
}

// runEmbedProvidersReload re-reads the list every interval until ctx ends.
func runEmbedProvidersReload(ctx context.Context, every time.Duration, get func(context.Context) (*siteconfig.Config, error), log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			applyEmbedProviders(ctx, get, log)
		}
	}
}
