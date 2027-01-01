package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
)

// Theme preview: an owner or editor can browse the public site rendered with
// any installed theme. The admin mints a signed, expiring token for one theme
// (only a signed-in owner or editor can reach that route); the token turns into
// a cookie on the public site. Preview responses are never cached or shared.
//
// The token is a bearer link, not tied to a user or session: whoever holds it
// can see the theme rendered over the already-published content for an hour
// (no drafts, nothing private), and the cookie it sets outlives a logout.
// That is deliberate for v1-18; docs/THEMES.md says so.
const (
	previewParam  = "hm_theme_preview"
	previewCookie = "hm_theme_preview"
	previewTTL    = time.Hour
)

type themePreview struct {
	key []byte
	mgr *packages.Manager
	// secureCookie is ADMIN_COOKIE_SECURE: the preview cookie is Secure at
	// least that often (see cookieSecure).
	secureCookie bool
}

// cookieSecure is the Secure attribute of the preview cookie: set when the
// operator asked for Secure cookies, over TLS, or behind a trusted proxy that
// says it terminated TLS (the same rule as the admin's cookies).
func (p *themePreview) cookieSecure(r *http.Request) bool {
	if p.secureCookie || r.TLS != nil {
		return true
	}
	return middleware.IsTrustedProxy(r.RemoteAddr) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// newThemePreview derives its signing key from the server secret, so it never
// shares a MAC domain with another feature.
func (s *Server) newThemePreview() *themePreview {
	if s.packages == nil {
		return nil
	}
	return &themePreview{key: previewKey(s.cfg.Secret), mgr: s.packages, secureCookie: s.cfg.AdminCookieSecure}
}

func previewKey(secret string) []byte { return previewKeyFor(secret, "hatamoto/theme-preview") }

// previewKeyFor derives a signing key from the server secret for one purpose.
func previewKeyFor(secret, purpose string) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(purpose))
	return m.Sum(nil)
}

func (p *themePreview) sign(payload string) string {
	m := hmac.New(sha256.New, p.key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Token is the signed value that starts a preview of theme.
func (p *themePreview) Token(theme string, now time.Time) string {
	payload := theme + "|" + strconv.FormatInt(now.Add(previewTTL).Unix(), 10)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + p.sign(payload)
}

// verify returns the theme a token or cookie value names.
func (p *themePreview) verify(v string, now time.Time) (string, bool) {
	enc, sig, ok := strings.Cut(v, ".")
	if !ok {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return "", false
	}
	payload := string(raw)
	if !hmac.Equal([]byte(sig), []byte(p.sign(payload))) {
		return "", false
	}
	theme, exp, ok := strings.Cut(payload, "|")
	if n, err := strconv.ParseInt(exp, 10, 64); !ok || err != nil || now.Unix() > n {
		return "", false
	}
	return theme, true
}

// engine returns the preview engine the request's cookie selects, or nil.
func (p *themePreview) engine(r *http.Request) *render.Engine {
	if p == nil {
		return nil
	}
	c, err := r.Cookie(previewCookie)
	if err != nil {
		return nil
	}
	theme, ok := p.verify(c.Value, time.Now())
	if !ok {
		return nil
	}
	eng, err := p.mgr.PreviewEngine(r.Context(), theme)
	if err != nil {
		return nil // the theme was uninstalled: show the real site
	}
	return eng
}

// start handles ?hm_theme_preview=<token|off>: it sets or clears the cookie and
// redirects to the same URL without the parameter. It reports whether it
// answered the request.
func (p *themePreview) start(w http.ResponseWriter, r *http.Request) bool {
	if p == nil {
		return false
	}
	tok := r.URL.Query().Get(previewParam)
	if tok == "" {
		return false
	}
	c := &http.Cookie{Name: previewCookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: p.cookieSecure(r)}
	switch _, ok := p.verify(tok, time.Now()); {
	case tok == "off" || !ok:
		c.MaxAge, c.Value = -1, ""
	default:
		c.Value, c.MaxAge = tok, int(previewTTL.Seconds())
	}
	http.SetCookie(w, c)
	q := r.URL.Query()
	q.Del(previewParam)
	u := url.URL{Path: r.URL.Path, RawQuery: q.Encode()}
	w.Header().Set("Cache-Control", cachePrivate)
	http.Redirect(w, r, safeLocalPath(u.String()), http.StatusSeeOther)
	return true
}

// forRequest answers a preview start, or returns the handlers, writer and request to use
// for r: the originals, or copies that render with another engine and never cache (an
// as-of view of the past, a branch view, a preview site or a theme preview, in that order).
func (h *renderHandlers) forRequest(w http.ResponseWriter, r *http.Request) (*renderHandlers, http.ResponseWriter, *http.Request, bool) {
	if h.asOfReq == nil {
		if src := exportAsOfFrom(r.Context()); src != nil {
			// A CLI render: the source goes on the context here, not before, because
			// contentsource.From below would skip the engine.
			eng, err := src.engineFor()
			if err != nil {
				http.Error(w, "as-of render unavailable", http.StatusInternalServerError)
				return nil, w, r, true
			}
			hp := *h
			hp.engine, hp.uncached, hp.log404, hp.asOfReq, hp.asOfPlain = eng, true, nil, src, true
			return &hp, &asOfWriter{ResponseWriter: w}, r.WithContext(contentsource.With(r.Context(), src)), false
		}
	}
	if h.asOfReq != nil || contentsource.From(r.Context()) != nil {
		return h, w, r, false // already as-of (handleFormPage -> catch-all)
	}
	if src, ok := h.asOfGate.requestSource(r); ok {
		if eng, err := src.engineFor(); err == nil {
			hp := *h
			hp.engine, hp.uncached, hp.log404, hp.asOfReq = eng, true, nil, src
			ctx := contentsource.With(r.Context(), src)
			if src.themeInfo != nil {
				info := *src.themeInfo // a copy per request: the retry writes Fallback
				ctx = withAsOfTheme(ctx, &info)
			}
			if src.old {
				hp.asOfFallback = src.todayEngine
				if hp.buildView != nil {
					hp.buildView = inPreviewTheme(h.buildView, eng.ThemeName())
				}
			}
			return &hp, newAsOfWriter(w), r.WithContext(ctx), false
		} else if h.logger != nil {
			h.logger.Warn("as-of: engine unavailable", "error", err)
		}
	}
	if branchPresent(r) {
		if src, bar, ok := h.branchView.requestSource(r); ok {
			hp := *h
			hp.uncached, hp.log404, hp.siteBar = true, nil, bar.decorate
			return &hp, newAsOfWriter(w), r.WithContext(contentsource.With(r.Context(), src)), false
		}
		// The cookie no longer renders a branch (logout, closed branch, lost role). Drop it,
		// so forms are not refused on a live page that shows no branch bar.
		if h.branchView != nil {
			h.branchView.clearCookie(w, r)
		}
	}
	if src, bar, ended, ok := h.previewSites.requestSource(r); ended {
		h.previewSites.writeEnded(w, r)
		return nil, w, r, true
	} else if ok {
		var cs contentsource.Source = src
		decorate := bar.decorate
		if bar.branchID != nil {
			bsrc, b, bEnded, bOK := h.branchView.forLink(r.Context(), *bar.branchID, bar.includeDrafts)
			if bEnded || h.branchView == nil { // no gate: the branch cannot be shown, so the link is over
				h.previewSites.writeEnded(w, r)
				return nil, w, r, true
			}
			if !bOK {
				return h, w, r, false // lookup error: live, as a failed site lookup does today
			}
			cs, decorate = bsrc, branchBar{name: b.Name, link: true}.decorate
		}
		hp := *h
		hp.uncached, hp.log404, hp.siteBar = true, nil, decorate
		hp.previewSite = true
		return &hp, newAsOfWriter(w), r.WithContext(contentsource.With(r.Context(), cs)), false
	}
	if h.preview.start(w, r) {
		return nil, w, r, true
	}
	eng := h.preview.engine(r)
	if eng == nil {
		return h, w, r, false
	}
	hp := *h
	hp.engine, hp.uncached = eng, true
	if h.buildView != nil {
		hp.buildView = inPreviewTheme(h.buildView, eng.ThemeName())
	}
	return &hp, w, r, false
}

// overrideAssets makes the active engine serve another theme's assets: the as-of
// view's theme for a verified past-date request, else the preview theme's for
// requests carrying a preview cookie (the stylesheet is fingerprinted per theme).
func overrideAssets(p *themePreview, g *asOfGate, active *render.Engine) {
	if p == nil && g == nil {
		return
	}
	active.OverrideAssets(func(r *http.Request) http.Handler {
		var eng *render.Engine
		if g != nil && asOfPresent(r) {
			if src, ok := g.requestSource(r); ok {
				if eng, _ = src.engineFor(); eng != nil {
					return privateAssets(eng.AssetHandler(), func() http.Handler {
						if te, err := src.todayEngine(); err == nil {
							if e, ok := te.(*render.Engine); ok {
								return e.AssetHandler()
							}
						}
						return nil
					})
				}
			}
		}
		if p != nil {
			eng = p.engine(r)
		}
		if eng == nil {
			return nil
		}
		return privateAssets(eng.AssetHandler(), nil)
	})
}

// privateAssets serves another theme's assets with private, no-store, whatever
// the asset handler sets, so a shared cache never keeps them under a live URL.
// A 404 from h falls through to today (when not nil): a page rendered in today's
// theme after the old one failed links today's bundle, not the old one's. The
// retry starts from the headers the request came in with, not the 404's.
func privateAssets(h http.Handler, today func() http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var saved http.Header
		if today != nil {
			saved = w.Header().Clone()
		}
		pw := &privateWriter{ResponseWriter: w, out: w, hold404: today != nil}
		h.ServeHTTP(pw, r)
		if !pw.held {
			return
		}
		if th := today(); th != nil {
			hdr := w.Header()
			for k := range hdr {
				delete(hdr, k)
			}
			for k, v := range saved {
				hdr[k] = v
			}
			pw.held, pw.hold404 = false, false
			th.ServeHTTP(pw, r)
			return
		}
		pw.release()
	})
}

// privateWriter forces Cache-Control to private, no-store when the header is
// written and can hold back a 404 so another handler may answer instead.
type privateWriter struct {
	http.ResponseWriter
	// out receives the body; it is the same writer, held as an io.Writer.
	out                  io.Writer
	hold404, held, wrote bool
	// escape is set when the handler answered with HTML (an error page or a
	// redirect link echoing the request path); assets are never HTML.
	escape bool
}

func (p *privateWriter) WriteHeader(code int) {
	if p.wrote || p.held {
		return
	}
	if p.hold404 && code == http.StatusNotFound {
		p.held = true
		return
	}
	p.wrote = true
	p.ResponseWriter.Header().Set("Cache-Control", cachePrivate)
	p.ResponseWriter.Header().Set("X-Content-Type-Options", "nosniff")
	if !staticAssetType(p.ResponseWriter.Header().Get("Content-Type")) {
		// Anything that is not a known static asset (error pages, redirect
		// links echoing the request path) is served as escaped plain text.
		p.escape = true
		p.ResponseWriter.Header().Set("Content-Type", "text/plain; charset=utf-8")
		p.ResponseWriter.Header().Del("Content-Length")
	}
	p.ResponseWriter.WriteHeader(code)
}

func (p *privateWriter) Write(b []byte) (int, error) {
	if p.held {
		return len(b), nil
	}
	if !p.wrote {
		p.WriteHeader(http.StatusOK)
	}
	if p.escape {
		if _, err := io.WriteString(p.out, html.EscapeString(string(b))); err != nil {
			return 0, err
		}
		return len(b), nil
	}
	return p.out.Write(b)
}

// staticAssetType reports whether ct is a non-HTML static asset type that may
// be passed through unescaped.
func staticAssetType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0]))
	switch {
	case strings.HasPrefix(ct, "image/"), strings.HasPrefix(ct, "font/"), strings.HasPrefix(ct, "audio/"), strings.HasPrefix(ct, "video/"):
		return ct != "image/svg+xml"
	}
	switch ct {
	case "text/css", "text/javascript", "application/javascript", "application/json",
		"application/font-woff", "application/font-woff2", "application/octet-stream", "application/wasm":
		return true
	}
	return false
}

// release sends the held 404 with an empty body.
func (p *privateWriter) release() {
	p.held, p.hold404 = false, false
	p.WriteHeader(http.StatusNotFound)
}

// inPreviewTheme wraps a view builder so the view is built for the previewed
// theme (its string overrides), not the active one.
func inPreviewTheme(build func(context.Context, *http.Request, *routeResult) (*render.PageView, error), theme string) func(context.Context, *http.Request, *routeResult) (*render.PageView, error) {
	return func(ctx context.Context, r *http.Request, rr *routeResult) (*render.PageView, error) {
		return build(withPreviewTheme(ctx, theme), r, rr)
	}
}
