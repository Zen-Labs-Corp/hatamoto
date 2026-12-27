// Package oauthhttp serves the OAuth endpoints of MCP sign-in (ADR 0020): discovery
// metadata, client registration, the authorization request, token issue and revocation. Every answer is
// Cache-Control: no-store.
package oauthhttp

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/mcpoauth"
	"hatamoto.dev/core/internal/middleware"
)

// Store is what the handlers need from the grant store; *mcpoauth.Store implements it.
type Store interface {
	RegisterClient(ctx context.Context, name string, redirectURIs []string) (mcpoauth.Client, error)
}

// TokenStore is what the token and revocation endpoints need; *mcpoauth.Store implements it.
type TokenStore interface {
	GetClient(ctx context.Context, id uuid.UUID) (mcpoauth.Client, error)
	ExchangeCode(ctx context.Context, in mcpoauth.ExchangeInput, allow mcpoauth.AllowFunc) (mcpoauth.Pair, error)
	Rotate(ctx context.Context, in mcpoauth.RotateInput, allow mcpoauth.AllowFunc) (mcpoauth.Pair, error)
	RevokeByToken(ctx context.Context, token string, clientID uuid.UUID) (mcpoauth.RevokedGrant, bool, error)
}

// AuthorizeStore is what the authorization endpoint needs; *mcpoauth.Store implements it.
type AuthorizeStore interface {
	GetClient(ctx context.Context, id uuid.UUID) (mcpoauth.Client, error)
	CreatePending(ctx context.Context, in mcpoauth.PendingInput) (string, error)
}

// Deps are the handlers' collaborators.
type Deps struct {
	Store    Store                      // nil: registration answers like an unknown route
	Origin   string                     // scheme://host of the public base URL; "" = off
	Enabled  func(context.Context) bool // the owner switch; nil = off
	NotFound http.Handler               // the answer of an unknown route
	Logger   *slog.Logger
	Tokens   TokenStore                                // nil: token and revoke answer like an unknown route
	Allow    mcpoauth.AllowFunc                        // asked before anything is issued; nil refuses
	Audit    func(ctx context.Context, ev audit.Event) // admin audit events; nil drops them
	Now      func() time.Time                          // nil = time.Now

	Authorize AuthorizeStore          // nil: authorize answers like an unknown route
	SignInURL func(req string) string // the admin sign-in link whose next is the consent page; nil = off
}

// Limits per client IP (IPv6 by /64): a burst, then one request every two seconds.
const (
	TokenRate, TokenBurst   = 0.5, 20
	RevokeRate, RevokeBurst = 0.5, 10

	AuthorizeRate, AuthorizeBurst = 0.5, 20
)

// Handler serves the OAuth endpoints.
type Handler struct {
	d         Deps
	regLimit  *middleware.RateLimiter
	tokLimit  *middleware.RateLimiter
	revLimit  *middleware.RateLimiter
	authLimit *middleware.RateLimiter
	grace     *graceCache
}

// ForgetGrants drops the cached pairs of revoked grants (wired to mcpoauth.Store.OnRevoke).
func (h *Handler) ForgetGrants(ids []uuid.UUID) { h.grace.forget(ids) }

// New returns a Handler over d.
func New(d Deps) *Handler {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Handler{
		d:         d,
		regLimit:  middleware.NewRateLimiter(RegisterRate, RegisterBurst).ByIPv6Prefix(),
		tokLimit:  middleware.NewRateLimiter(TokenRate, TokenBurst).ByIPv6Prefix(),
		revLimit:  middleware.NewRateLimiter(RevokeRate, RevokeBurst).ByIPv6Prefix(),
		authLimit: middleware.NewRateLimiter(AuthorizeRate, AuthorizeBurst).ByIPv6Prefix(),
		grace:     newGraceCache(d.Now),
	}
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
	r.Group("", noStore, h.gate, h.authLimit.Middleware).HandleFunc("GET "+AuthorizePath, h.handleAuthorize)
	r.Group("", noStore, h.gate, h.regLimit.Middleware).HandleFunc("POST "+RegisterPath, h.handleRegister)
	r.Group("", noStore, h.gate, h.tokLimit.Middleware).HandleFunc("POST "+TokenPath, h.handleToken)
	r.Group("", noStore, h.gate, h.revLimit.Middleware).HandleFunc("POST "+RevokePath, h.handleRevoke)
}
