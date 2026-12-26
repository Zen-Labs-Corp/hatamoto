// Package oauthhttp serves the OAuth endpoints of MCP sign-in (ADR 0020): discovery
// metadata and client registration; the token, revocation and authorization endpoints
// join later. Every answer is Cache-Control: no-store.
package oauthhttp

import (
	"context"
	"log/slog"
	"net/http"

	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/mcpoauth"
	"hatamoto.dev/core/internal/middleware"
)

// Store is what the handlers need from the grant store; *mcpoauth.Store implements it.
type Store interface {
	RegisterClient(ctx context.Context, name string, redirectURIs []string) (mcpoauth.Client, error)
}

// Deps are the handlers' collaborators.
type Deps struct {
	Store    Store                      // nil: registration answers like an unknown route
	Origin   string                     // scheme://host of the public base URL; "" = off
	Enabled  func(context.Context) bool // the owner switch; nil = off
	NotFound http.Handler               // the answer of an unknown route
	Logger   *slog.Logger
}

// Handler serves the OAuth endpoints.
type Handler struct {
	d        Deps
	regLimit *middleware.RateLimiter
}

// New returns a Handler over d.
func New(d Deps) *Handler {
	return &Handler{d: d, regLimit: middleware.NewRateLimiter(RegisterRate, RegisterBurst).ByIPv6Prefix()}
}

// on reports whether the endpoints answer: the switch is on and the origin is known.
func (h *Handler) on(ctx context.Context) bool {
	return h.d.Enabled != nil && h.d.Origin != "" && h.d.Enabled(ctx)
}

// noStore marks every answer uncacheable, so a cached 404 cannot outlive the switch.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		next.ServeHTTP(w, r)
	})
}

// gate answers like an unknown route while the endpoints are off.
func (h *Handler) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.on(r.Context()) {
			h.notFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) notFound(w http.ResponseWriter, r *http.Request) {
	if h.d.NotFound != nil {
		h.d.NotFound.ServeHTTP(w, r)
		return
	}
	jsonx.WriteError(w, http.StatusNotFound, "not found")
}

// writeOAuthError answers with an RFC 6749 error body; desc is a fixed string.
func writeOAuthError(w http.ResponseWriter, status int, code, desc string) {
	jsonx.WriteJSON(w, status, map[string]string{"error": code, "error_description": desc})
}

// Mount registers the routes on r.
func (h *Handler) Mount(r *httpx.Group) {
	meta := r.Group("", noStore, h.gate)
	meta.HandleFunc("GET "+mcpoauth.ResourceMetadataPath, h.handleResourceMetadata)
	meta.HandleFunc("GET "+mcpoauth.ResourceMetadataPath+mcpoauth.ResourcePath, h.handleResourceMetadata)
	meta.HandleFunc("GET "+AuthServerMetadataPath, h.handleServerMetadata)
	r.Group("", noStore, h.gate, h.regLimit.Middleware).HandleFunc("POST "+RegisterPath, h.handleRegister)
}
