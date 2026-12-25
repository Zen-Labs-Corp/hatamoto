package server

import (
	"bytes"
	"context"
	"time"

	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
)

// asOfThemeInfo is the theme a past-date page renders with, for its notice.
type asOfThemeInfo struct {
	Name, Version string // Name "" is the built-in theme
	Fallback      string // "" or a packages.Fallback* reason: the page is in today's theme
}

type asOfThemeKey struct{}

func withAsOfTheme(ctx context.Context, info *asOfThemeInfo) context.Context {
	return context.WithValue(ctx, asOfThemeKey{}, info)
}

// asOfThemeFrom is the info applyAsOfTheme stored; nil on live requests.
func asOfThemeFrom(ctx context.Context) *asOfThemeInfo {
	info, _ := ctx.Value(asOfThemeKey{}).(*asOfThemeInfo)
	return info
}

// applyAsOfTheme points hp (this request's own copy of h) at the theme active
// at at and returns a ctx carrying the notice info. Live handlers never call it.
func (h *renderHandlers) applyAsOfTheme(ctx context.Context, hp *renderHandlers, at time.Time) context.Context {
	if h.asOfTheme == nil {
		return ctx
	}
	t := h.asOfTheme(ctx, at)
	if t.Err != nil {
		h.logger.WarnContext(ctx, "as-of: theme", "theme", t.Name, "version", t.Version, "fallback", t.Fallback, "error", t.Err)
	}
	if t.Engine != nil {
		hp.asOfFallback, hp.engine = hp.engine, t.Engine
		if hp.buildView != nil {
			hp.buildView = inPreviewTheme(hp.buildView, t.Engine.ThemeName())
		}
	}
	return withAsOfTheme(ctx, &asOfThemeInfo{Name: t.Name, Version: t.Version, Fallback: t.Fallback})
}

// renderAsOfFallback renders v again with today's engine after the old theme
// failed on this page, and records that in the notice info. It reports false
// when h is not an as-of copy with an old engine.
func (h *renderHandlers) renderAsOfFallback(ctx context.Context, buf *bytes.Buffer, v *render.PageView, err error) bool {
	if h.asOfFallback == nil {
		return false
	}
	info := asOfThemeFrom(ctx)
	if info == nil {
		return false
	}
	buf.Reset()
	if ferr := h.asOfFallback.RenderPage(buf, v); ferr != nil {
		buf.Reset()
		return false
	}
	h.logger.WarnContext(ctx, "as-of: page failed in the old theme, rendered in today's", "theme", info.Name, "version", info.Version, "error", err)
	info.Fallback = packages.FallbackRender
	return true
}

// asOfThemeLine is the notice sentence for a past-date page. It is plain text:
// the caller escapes it. "" when info is nil.
func asOfThemeLine(info *asOfThemeInfo) string {
	if info == nil {
		return ""
	}
	label := "the built-in theme"
	if info.Name != "" {
		label = info.Name
		if info.Version != "" {
			label += " " + info.Version
		}
	}
	var why string
	switch info.Fallback {
	case "":
		return "Theme: " + label + " (as it was then)"
	case packages.FallbackRevoked:
		why = "was revoked"
	case packages.FallbackUntrusted:
		why = "is not signed by a key this site trusts"
	case packages.FallbackMissing:
		why = "was not kept on this site"
	default: // invalid, render
		why = "could not be loaded by this version of Hatamoto"
	}
	return "Shown in today's theme: " + label + " " + why + "."
}
