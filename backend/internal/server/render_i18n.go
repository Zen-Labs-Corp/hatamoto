package server

import (
	"context"
	"net/http"
	"net/url"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/render"
)

// applyLocalizer sets v.Localizer for the page's locale. With no owner or pack text in
// the store it sets the English localizer without any locale work.
func (s *Server) applyLocalizer(ctx context.Context, v *render.PageView) {
	if s.i18n == nil {
		return
	}
	snap := s.i18n.Get(ctx)
	if !snap.Localized() {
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
// one, with no parsing or allocation, without owner or pack text. Else it is the
// locale of path's prefix on a multi-locale site, or the site default.
func (s *Server) visitorLocalizer(ctx context.Context, path string) i18n.Localizer {
	if s.i18n == nil {
		return i18n.Localizer{}
	}
	snap := s.i18n.Get(ctx)
	if !snap.Localized() {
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
	return snap.For(visitorLocale(ctx, set, path, def))
}

// visitorLocale is the locale of a response outside the page view: the locale
// of path's prefix on a multi-locale site, else def. A hidden locale is not
// selected: it falls back like the page renderer does.
func visitorLocale(ctx context.Context, set *entity.LocaleSet, path, def string) string {
	if tag, ok := servedLocale(ctx, set, path); ok {
		return tag
	}
	return def
}

// servedLocale is the locale of path's prefix when the request may see it: a
// hidden locale answers like any unknown path unless previewed.
func servedLocale(ctx context.Context, set *entity.LocaleSet, path string) (string, bool) {
	tag, _, ok := set.Resolve(path)
	return tag, ok && (!set.IsHidden(tag) || hiddenLocalesServed(ctx))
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

// visitorText is id's text in the visitor's locale for a response outside the
// page view: the Referer's locale prefix, else the site default.
func (s *Server) visitorText(r *http.Request, id string) string {
	return s.visitorLocalizer(r.Context(), pagePath(r.Referer())).OrEnglish().T(id)
}

// visitorError is http.Error with a visitor-locale body.
func (s *Server) visitorError(w http.ResponseWriter, r *http.Request, status int, id string) {
	http.Error(w, s.visitorText(r, id), status)
}
