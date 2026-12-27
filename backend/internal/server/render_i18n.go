package server

import (
	"context"
	"net/url"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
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

// visitorLocalizer resolves public text outside the page view (form messages,
// standalone pages). It is the zero Localizer without a store and the English
// one, with no parsing or allocation, without overrides. Else it is the
// locale of path's prefix on a multi-locale site, or the site default.
func (s *Server) visitorLocalizer(ctx context.Context, path string) i18n.Localizer {
	if s.i18n == nil {
		return i18n.Localizer{}
	}
	snap := s.i18n.Get(ctx)
	if !snap.HasOverrides() {
		return snap.For("")
	}
	var set *entity.LocaleSet
	if us, err := s.urlSnapshotOrErr(ctx); err == nil {
		set = us.Locales()
	}
	def := ""
	if s.siteConfig != nil {
		if cfg, err := s.siteConfig.Get(ctx); err == nil {
			def = defaultStringsTag(set, siteLanguage(cfg))
		}
	}
	return snap.For(visitorLocale(set, path, def))
}

// visitorLocale is the locale of a response outside the page view: the locale
// of path's prefix on a multi-locale site, else def.
func visitorLocale(set *entity.LocaleSet, path, def string) string {
	if tag, _, ok := set.Resolve(path); ok {
		return tag
	}
	return def
}

// pagePath is the path of the first non-empty URL that parses with a path
// ("" for none).
func pagePath(urls ...string) string {
	for _, raw := range urls {
		if raw == "" {
			continue
		}
		if u, err := url.Parse(raw); err == nil && u.Path != "" {
			return u.Path
		}
	}
	return ""
}
