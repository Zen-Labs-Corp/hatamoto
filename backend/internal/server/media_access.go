package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authzsubject"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/staticexport"
	"hatamoto.dev/sdk"
)

// mediaAccessIndex finds the gated media item a /media/ path belongs to.
type mediaAccessIndex interface {
	Lookup(ctx context.Context, rel string) (media.Gated, bool, error)
}

// mediaAccessChecker asks the access provider whether a visitor may open a
// gated media item.
type mediaAccessChecker interface {
	GrantedMedia(ctx context.Context, cookies map[string]string, id string, req sdk.AccessRequirement) bool
}

// mediaGate decides who may fetch a gated media file. A nil *mediaGate gates
// nothing.
type mediaGate struct {
	index    mediaAccessIndex
	check    mediaAccessChecker
	provider func() (pluginhost.AccessProviderInfo, bool)
	// staff reports whether the request carries an admin session that may
	// update the media item.
	staff func(r *http.Request, id uuid.UUID) bool
}

// gateDeletedMedia decides a path that belongs only to deleted media items:
// served privately inside an authorised as-of view whose time the item existed
// at, 404 otherwise. Undecided for any other path, or when the index never
// loaded and no change was seen (live files must keep serving). While a media
// change is pending and no reload succeeded, nothing is served: the deleted file
// may be any path, so every request gets 503.
func (s *Server) gateDeletedMedia(w http.ResponseWriter, r *http.Request, rel string) (http.ResponseWriter, bool, bool) {
	spans, found, err := s.mediaDeleted.lookup(r.Context(), rel)
	if err != nil {
		if s.logger != nil {
			s.logger.ErrorContext(r.Context(), "media: deleted index unavailable", "error", err)
		}
		if errors.Is(err, errDeletedIndexStale) {
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("Retry-After", "5")
			writeError(w, http.StatusServiceUnavailable, "media unavailable")
			return w, false, true
		}
		return w, true, false
	}
	if !found {
		return w, true, false
	}
	if at, ok := s.asOf.verify(r); ok {
		for _, sp := range spans {
			if sp.covers(at) {
				return &gatedWriter{ResponseWriter: w}, true, true
			}
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeError(w, http.StatusNotFound, "file not found") // same body as the missing-file branch
	return w, false, true
}

// gateMedia decides a /media/ request for rel before anything of the file is
// read. It returns the writer to serve with and whether to serve; when it
// reports false the response is already written. An ungated file gets w back
// untouched.
func (s *Server) gateMedia(w http.ResponseWriter, r *http.Request, rel string) (http.ResponseWriter, bool) {
	if w2, serve, decided := s.gateDeletedMedia(w, r, rel); decided {
		return w2, serve
	}
	g := s.mediaGate
	if g == nil || g.index == nil {
		return w, true
	}
	gated, ok, err := g.index.Lookup(r.Context(), rel)
	if err != nil {
		if s.logger != nil {
			s.logger.ErrorContext(r.Context(), "media access: index unavailable", "error", err)
		}
		w.Header().Set("Cache-Control", "private, no-store")
		writeError(w, http.StatusServiceUnavailable, "media unavailable")
		return w, false
	}
	if !ok {
		return w, true
	}
	gw := &gatedWriter{ResponseWriter: w}
	if g.staff != nil && g.staff(r, gated.ID) {
		return gw, true
	}
	info, hasProvider := pluginhost.AccessProviderInfo{}, false
	if g.provider != nil {
		info, hasProvider = g.provider()
	}
	if hasProvider && g.mediaGranted(r, gated, info) {
		return gw, true
	}
	s.denyMedia(gw, r, gated, info, hasProvider)
	return gw, false
}

// mediaGranted asks the provider, only for a request that carries its session
// cookie and an item whose level a provider can decide.
func (g *mediaGate) mediaGranted(r *http.Request, gated media.Gated, info pluginhost.AccessProviderInfo) bool {
	if g.check == nil || info.Session == "" || !gated.Access.Checkable() {
		return false
	}
	if c, err := r.Cookie(info.Session); err != nil || c.Value == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), entryAccessTimeout)
	defer cancel()
	ok := g.check.GrantedMedia(ctx, providerCookies(r, info), gated.ID.String(),
		sdk.AccessRequirement{Level: string(gated.Access.Level), Tiers: gated.Access.Tiers})
	return ok && ctx.Err() == nil
}

// mediaStaff reports whether the request has a valid admin session whose
// subject may update the media item. Any error counts as no.
func (s *Server) mediaStaff(r *http.Request, id uuid.UUID) bool {
	if s.authService == nil || s.mediaService == nil {
		return false
	}
	c, err := r.Cookie(auth.SessionCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	ctx := r.Context()
	claims, err := s.authService.ValidateSession(ctx, c.Value)
	if err != nil || claims == nil {
		return false
	}
	m, err := s.mediaService.Get(ctx, id)
	if err != nil {
		return false
	}
	ok, err := authz.Can(ctx, authzsubject.ForSession(claims.UserID.String(), claims.Role), authz.ActionMediaUpdate, m.AuthzObject())
	if err != nil {
		if s.logger != nil {
			s.logger.WarnContext(ctx, "authz check failed", "action", string(authz.ActionMediaUpdate), "err", err)
		}
		return false
	}
	return ok
}

// gatedWriter makes every response of a gated file private: it sets the
// headers and drops the ETag when the header is written, so each early return
// of the serving code is covered. Every serving path calls WriteHeader before
// its first byte; Write is deliberately not wrapped, so the file bytes reach
// the response the same way as for an ungated file.
type gatedWriter struct {
	http.ResponseWriter
	wrote bool
}

func (g *gatedWriter) prepare() {
	if g.wrote {
		return
	}
	g.wrote = true
	h := g.ResponseWriter.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Robots-Tag", "noindex")
	h.Del("ETag")
}

func (g *gatedWriter) WriteHeader(code int) {
	g.prepare()
	g.ResponseWriter.WriteHeader(code)
}

func (g *gatedWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

// mediaGateRenderer is the engine's gate page.
type mediaGateRenderer interface {
	RenderGate(w io.Writer, v *render.PageView, gateType string, content map[string]any, status int) error
}

// denyMedia answers 403. HEAD gets the bare status, with no size of the file;
// GET gets the provider's gate section in the site theme.
func (s *Server) denyMedia(w http.ResponseWriter, r *http.Request, gated media.Gated, info pluginhost.AccessProviderInfo, hasProvider bool) {
	w.Header().Set(staticexport.GatedHeader, "media")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	content := map[string]any{"media_id": gated.ID.String(), "level": string(gated.Access.Level)}
	if gated.Access.Level == entity.LevelTiers {
		content["tiers"] = append([]string(nil), gated.Access.Tiers...)
	}
	gateType := ""
	if hasProvider {
		gateType = info.GateType
	}
	if s.renderHandlers != nil {
		if body, ok := s.renderHandlers.mediaGatePage(r, gateType, content); ok {
			s.renderHandlers.writePage(w, r, http.StatusForbidden, body, pagePrivate)
			return
		}
	}
	http.Error(w, "403 This file needs access.", http.StatusForbidden)
}

// mediaGatePage renders the 403 page: the gate section when the theme has it,
// else the theme's error page. ok is false when the engine cannot render.
func (h *renderHandlers) mediaGatePage(r *http.Request, gateType string, content map[string]any) ([]byte, bool) {
	v := h.errorView(r, &routeResult{NotFound: true})
	v.Ctx = r.Context()
	var buf bytes.Buffer
	if gr, ok := h.engine.(mediaGateRenderer); ok {
		err := gr.RenderGate(&buf, v, gateType, content, http.StatusForbidden)
		if err == nil {
			return buf.Bytes(), true
		}
		if !errors.Is(err, render.ErrNoGateSection) {
			h.countRenderFailure()
			return nil, false
		}
		buf.Reset()
	}
	if err := h.engine.RenderError(&buf, v, http.StatusForbidden); err != nil {
		h.countRenderFailure()
		return nil, false
	}
	return buf.Bytes(), true
}
