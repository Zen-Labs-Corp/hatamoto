package server

import (
	"context"
	"log/slog"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18nstore"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
)

// languagePackSource adapts the package manager to the i18n store: the public
// and admin catalogs of every installed pack that still loads.
func languagePackSource(m *packages.Manager) i18nstore.PackSource {
	return func(ctx context.Context) ([]*i18n.PackFile, error) {
		lps, err := m.LanguagePacks(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]*i18n.PackFile, 0, 2*len(lps))
		for _, lp := range lps {
			if lp.Pack.Public != nil {
				out = append(out, lp.Pack.Public)
			}
			if lp.Pack.Admin != nil {
				out = append(out, lp.Pack.Admin)
			}
		}
		return out, nil
	}
}

// wireLanguagePacks makes the package manager tell the i18n store to reload
// its packs when the installed set changes.
func (s *Server) wireLanguagePacks(opts *packages.Options) {
	opts.OnLanguagePacks = func(context.Context) {
		if s.i18n != nil {
			s.i18n.InvalidatePacks()
		}
	}
}

// servePacks serves installed language packs from s.i18n. They load lazily on
// the first read, not here.
func (s *Server) servePacks() {
	if s.i18n == nil || s.packages == nil {
		return
	}
	theme, err := i18n.ThemeCatalog(render.BuiltinStrings())
	if err != nil {
		s.logger.Error("i18n: built-in theme strings", slog.Any("error", err))
		theme = nil
	}
	s.i18n.SetPacks(languagePackSource(s.packages), theme)
	// Packs compile in the background after a change: what was rendered
	// meanwhile used the previous ones, so purge again once the new are in.
	s.i18n.OnPacksReloaded(func() { s.onThemeChange(context.Background()) })
}
