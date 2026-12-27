package server

import (
	"context"

	"hatamoto.dev/core/internal/render"
)

// applyLocalizer sets v.Localizer for the page's locale. With no override in
// the store it sets the English localizer without any locale work.
func (s *Server) applyLocalizer(ctx context.Context, v *render.PageView) {
	if s.i18n == nil {
		return
	}
	snap := s.i18n.Get(ctx)
	if !snap.HasOverrides() {
		v.Localizer = snap.For("")
		return
	}
	loc := v.Locale
	if loc == "" && s.siteConfig != nil {
		if cfg, err := s.siteConfig.Get(ctx); err == nil {
			loc = defaultStringsTag(s.urlSnapshot(ctx).Locales(), siteLanguage(cfg))
		}
	}
	v.Localizer = snap.For(loc)
}
