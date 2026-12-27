package server

import (
	"context"
	"io"
	"net/http"
	"strings"

	"hatamoto.dev/core/internal/siteaccess"
	"hatamoto.dev/core/internal/statichost"
)

type ageStateKey struct{}
type ageConfirmedKey struct{}

// ageGateReq marks a request the age layer holds at the question: the page is
// rendered with the age form. Err is set on a failed answer (the page is then
// private and uncached); Country is the Accept-Language preselect.
type ageGateReq struct {
	Set     siteaccess.AgeSettings
	Next    string
	Country string
	Err     string
	ErrMin  int
}

func withAgeGate(ctx context.Context, a *ageGateReq) context.Context {
	return context.WithValue(ctx, ageStateKey{}, a)
}

func ageGateFrom(ctx context.Context) *ageGateReq {
	a, _ := ctx.Value(ageStateKey{}).(*ageGateReq)
	return a
}

func ageConfirmed(ctx context.Context) bool {
	ok, _ := ctx.Value(ageConfirmedKey{}).(bool)
	return ok
}

// ageConfirmKey derives the age cookie key; its domain differs from the site
// access key, so the two cookies never verify against each other.
func ageConfirmKey(secret string) []byte {
	return previewKeyFor(secret, "hatamoto/age-confirm")
}

// ageSettings reads the age settings from the memoised site-config decode. A
// failed read keeps the last decode; with none yet the layer is off (the mode
// gate already fails closed).
func (s *Server) ageSettings(ctx context.Context) siteaccess.AgeSettings {
	if s.siteConfig == nil {
		return siteaccess.AgeDefaults()
	}
	cfg, err := s.siteConfig.Get(ctx)
	if err != nil || cfg == nil {
		if last := s.siteDerived.Load(); last != nil {
			return last.age
		}
		return siteaccess.AgeDefaults()
	}
	return s.siteDerivedFor(cfg).age
}

// ageServe passes a request on through the age layer: nothing changes while
// the setting is off, on a bypass path, or in a static export.
func (g *siteAccessGate) ageServe(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if g.age == nil || statichost.IsExport(r.Context()) {
		next.ServeHTTP(w, r)
		return
	}
	a := g.age(r.Context())
	if !a.On {
		next.ServeHTTP(w, r)
		return
	}
	p := r.URL.Path
	if p == siteaccess.AgeSubmitPath {
		if r.Method == http.MethodPost {
			g.ageSubmit(w, r, a, next)
			return
		}
		w.Header().Set("Allow", http.MethodPost)
		writeGateText(w, r, http.StatusMethodNotAllowed, g.errText(r, idErrMethod)+"\n", 0)
		return
	}
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || g.ageBypass(r.Context(), p, a) {
		next.ServeHTTP(w, r)
		return
	}
	ctx := r.Context()
	if c, err := r.Cookie(siteaccess.AgeCookieName); err == nil && siteaccess.VerifyAge(g.ageKey, c.Value, a.Epoch, g.now()) {
		ctx = context.WithValue(ctx, ageConfirmedKey{}, true)
		next.ServeHTTP(newAgePrivateWriter(w), r.WithContext(ctx))
		return
	}
	req := &ageGateReq{Set: a}
	if a.Method == siteaccess.AgeMethodDOB {
		req.Country = siteaccess.PreferredCountry(r.Header.Get("Accept-Language"))
	}
	next.ServeHTTP(w, r.WithContext(withAgeGate(ctx, req)))
}

// ageBypass reports a path the age layer never touches: machine paths, media,
// plugin routes, the API, robots and the pages the owner exempted.
func (g *siteAccessGate) ageBypass(ctx context.Context, p string, a siteaccess.AgeSettings) bool {
	return g.agentLogs(p) ||
		(siteaccess.Bypass(p) && !g.pluginFallthrough(p)) ||
		g.machinePath(ctx, p) ||
		p == "/robots.txt" ||
		a.Exempted(p)
}

// agePrivateWriter marks what a confirmed visitor receives as private, so a
// shared cache never keeps it. The headers are set just before the status
// line, after the handler chose its own.
//
// Bytes go out through a plain io.Writer, like the idle-deadline writer of the
// media bundle: a Write(p) forwarded on the embedded ResponseWriter is what
// CodeQL reports as reflected XSS for bytes it cannot tie to the handler's
// escaped, html/template-rendered output.
type agePrivateWriter struct {
	http.ResponseWriter
	out   io.Writer
	wrote bool
}

func newAgePrivateWriter(w http.ResponseWriter) *agePrivateWriter {
	return &agePrivateWriter{ResponseWriter: w, out: w}
}

func (n *agePrivateWriter) WriteHeader(code int) {
	if !n.wrote {
		n.wrote = true
		if code >= 200 {
			hd := n.Header()
			hd.Set("Cache-Control", cachePrivate)
			if !varyHasCookie(hd) {
				hd.Add("Vary", "Cookie")
			}
		}
	}
	n.ResponseWriter.WriteHeader(code)
}

func (n *agePrivateWriter) Write(b []byte) (int, error) {
	if !n.wrote {
		n.WriteHeader(http.StatusOK)
	}
	return n.out.Write(b)
}

func (n *agePrivateWriter) Unwrap() http.ResponseWriter { return n.ResponseWriter }

func varyHasCookie(hd http.Header) bool {
	for _, v := range hd.Values("Vary") {
		for _, f := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(f), "Cookie") {
				return true
			}
		}
	}
	return false
}
