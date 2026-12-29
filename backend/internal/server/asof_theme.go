package server

import (
	"bytes"
	"context"
	"log/slog"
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

// asOfThemeFrom is the info forRequest stored; nil on live requests.
func asOfThemeFrom(ctx context.Context) *asOfThemeInfo {
	info, _ := ctx.Value(asOfThemeKey{}).(*asOfThemeInfo)
	return info
}

// asOfThemeFromHistory maps the resolved theme of a past date to what an as-of source
// is built from. today supplies today's theme when the old one cannot be used.
func asOfThemeFromHistory(t packages.AsOfTheme, today func() (asOfTheme, error)) (asOfTheme, error) {
	info := asOfThemeInfo{Name: t.Name, Version: t.Version, Fallback: t.Fallback}
	if t.Usable {
		return asOfTheme{Layers: t.Layers, Settings: t.Settings, Key: "v|" + t.Key,
			Note: asOfThemeLine(&info), Info: &info, Old: true, Transient: t.Transient}, nil
	}
	th, err := today()
	if err != nil {
		return th, err
	}
	th.Transient = th.Transient || t.Transient
	if t.Err != nil && t.Name == "" && t.Fallback == "" {
		return th, nil // nothing recorded (or a read that may pass: Transient): today's theme, no line
	}
	if t.Fallback != "" {
		th.Key += "|" + t.Fallback
	}
	th.Note, th.Info = asOfThemeLine(&info), &info
	return th, nil
}

// historyThemeAt is the as-of gate's theme hook: the theme version that was active at at,
// or today's theme with the reason. Only the as-of path calls it.
func (s *Server) historyThemeAt(ctx context.Context, at time.Time) (asOfTheme, error) {
	if s.packages == nil || s.packages.History == nil {
		return s.defaultThemeAt(ctx, at)
	}
	t := s.packages.AsOfTheme(ctx, at)
	if t.Err != nil {
		lvl := slog.LevelDebug // a fallback is a lasting state the notice already shows
		if t.Transient {
			lvl = slog.LevelWarn
		}
		s.logger.Log(ctx, lvl, "as-of: theme", "theme", t.Name, "version", t.Version, "fallback", t.Fallback, "error", t.Err)
	}
	th, err := asOfThemeFromHistory(t, func() (asOfTheme, error) { return s.defaultThemeAt(ctx, at) })
	if err == nil && th.Old {
		key := t.Key
		th.invalid = func(err error) { s.packages.NoteAsOfInvalid(key, err) }
	}
	return th, err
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
	eng, ferr := h.asOfFallback()
	if ferr == nil {
		buf.Reset()
		ferr = eng.RenderPage(buf, v)
	}
	if ferr != nil {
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
