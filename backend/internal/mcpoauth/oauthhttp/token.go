package oauthhttp

import (
	"context"
	"errors"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/mcpoauth"
)

const (
	maxFormBody    = 16 << 10
	rotateTimeout  = 10 * time.Second
	maxAccessLife  = int64(time.Hour / time.Second)
	formContentTyp = "application/x-www-form-urlencoded"
)

// tokenResponse is the RFC 6749 5.1 success body.
type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// readForm parses an x-www-form-urlencoded body of at most maxFormBody, refusing
// repeated parameters (RFC 6749 3.2). ok=false means invalid_request was written.
func readForm(w http.ResponseWriter, r *http.Request) (url.Values, bool) {
	const bad = "invalid_request"
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != formContentTyp {
		writeOAuthError(w, http.StatusBadRequest, bad, "content type must be application/x-www-form-urlencoded")
		return nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBody)
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, http.StatusBadRequest, bad, "request body is not a valid form")
		return nil, false
	}
	for _, v := range r.PostForm {
		if len(v) > 1 {
			writeOAuthError(w, http.StatusBadRequest, bad, "a parameter is repeated")
			return nil, false
		}
	}
	return r.PostForm, true
}

func (h *Handler) handleToken(w http.ResponseWriter, r *http.Request) {
	if h.d.Tokens == nil {
		h.notFound(w, r)
		return
	}
	form, ok := readForm(w, r)
	if !ok {
		return
	}
	clientID, err := uuid.Parse(form.Get("client_id"))
	if err != nil {
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "unknown client")
		return
	}
	switch form.Get("grant_type") {
	case "authorization_code":
		h.codeGrant(w, r, form, clientID)
	case "refresh_token":
		h.refreshGrant(w, r, form, clientID)
	case "":
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "grant_type is required")
	default:
		writeOAuthError(w, http.StatusBadRequest, "unsupported_grant_type", "grant type not supported")
	}
}

// allow is the hook asked before anything is issued; without one nobody is allowed.
func (h *Handler) allow() mcpoauth.AllowFunc {
	if h.d.Allow != nil {
		return h.d.Allow
	}
	return func(context.Context, mcpoauth.Person) error { return mcpoauth.ErrNotAllowed }
}

func (h *Handler) serverError(w http.ResponseWriter, err error) {
	if h.d.Logger != nil {
		h.d.Logger.Error("mcp oauth token failed", "err", err)
	}
	writeOAuthError(w, http.StatusInternalServerError, "server_error", "token request failed")
}

func (h *Handler) codeGrant(w http.ResponseWriter, r *http.Request, form url.Values, clientID uuid.UUID) {
	code, redirect, verifier, resource := form.Get("code"), form.Get("redirect_uri"), form.Get("code_verifier"), form.Get("resource")
	if code == "" || redirect == "" || verifier == "" || resource == "" {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "code, redirect_uri, code_verifier and resource are required")
		return
	}
	if resource != mcpoauth.Resource(h.d.Origin) {
		writeOAuthError(w, http.StatusBadRequest, "invalid_target", "unknown resource")
		return
	}
	client, err := h.d.Tokens.GetClient(r.Context(), clientID)
	if errors.Is(err, mcpoauth.ErrNotFound) {
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "unknown client")
		return
	}
	if err != nil {
		h.serverError(w, err)
		return
	}
	if !mcpoauth.MatchRedirect(client.RedirectURIs, redirect) {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "the grant is not valid")
		return
	}
	pair, err := h.d.Tokens.ExchangeCode(r.Context(), mcpoauth.ExchangeInput{
		Code: code, ClientID: clientID, RedirectURI: redirect, Verifier: verifier, Resource: resource,
	}, h.allow())
	switch {
	case errors.Is(err, mcpoauth.ErrCodeInvalid), errors.Is(err, mcpoauth.ErrCodeReused),
		errors.Is(err, mcpoauth.ErrUserGone), errors.Is(err, mcpoauth.ErrNotAllowed):
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "the grant is not valid")
		return
	case errors.Is(err, mcpoauth.ErrInvalidInput):
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "the request is not valid")
		return
	case err != nil:
		h.serverError(w, err)
		return
	}
	h.record(r, connectEvent(pair, client))
	h.writeTokens(w, pair)
}

func (h *Handler) refreshGrant(w http.ResponseWriter, r *http.Request, form url.Values, clientID uuid.UUID) {
	refresh := form.Get("refresh_token")
	if refresh == "" {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "refresh_token is required")
		return
	}
	// One audience: a missing resource means it, and the store compares it to the grant.
	resource := mcpoauth.Resource(h.d.Origin)
	if v := form.Get("resource"); v != "" && v != resource {
		writeOAuthError(w, http.StatusBadRequest, "invalid_target", "unknown resource")
		return
	}
	key := graceKeyOf(refresh, clientID, resource)
	// The rotation is shared by concurrent callers, so it must not die with one caller's request.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), rotateTimeout)
	defer cancel()
	pair, err := h.grace.do(key, func() (mcpoauth.Pair, error) {
		return h.d.Tokens.Rotate(ctx, mcpoauth.RotateInput{Refresh: refresh, ClientID: clientID, Resource: resource}, h.allow())
	})
	var re *mcpoauth.RefreshError
	switch {
	case errors.As(err, &re) && errors.Is(err, mcpoauth.ErrRefreshGrace):
		cached, ok := h.grace.get(key)
		if !ok || re.Role == "" {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "the grant is not valid")
			return
		}
		cached.Person.Role = re.Role // clamp with the live role, not the one cached at rotation
		h.writeTokens(w, cached)
		return
	case errors.As(err, &re) && errors.Is(err, mcpoauth.ErrRefreshReuse):
		h.record(r, reuseEvent(re))
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "the grant is not valid")
		return
	case errors.Is(err, mcpoauth.ErrInvalidToken), errors.Is(err, mcpoauth.ErrUserGone), errors.Is(err, mcpoauth.ErrNotAllowed):
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "the grant is not valid")
		return
	case err != nil:
		h.serverError(w, err)
		return
	}
	h.writeTokens(w, pair)
}

// writeTokens answers with pair; the scope is the grant's, clamped to the person's live role.
func (h *Handler) writeTokens(w http.ResponseWriter, pair mcpoauth.Pair) {
	live := mcpoauth.LiveScopes(pair.Scopes, pair.Person.Role)
	scopes := make([]string, len(live))
	for i, s := range live {
		scopes[i] = string(s)
	}
	life := int64(math.Ceil(pair.AccessExpires.Sub(h.d.Now()).Seconds()))
	jsonx.WriteJSON(w, http.StatusOK, tokenResponse{
		AccessToken: pair.Access, TokenType: "Bearer", ExpiresIn: min(max(life, 1), maxAccessLife),
		RefreshToken: pair.Refresh, Scope: strings.Join(scopes, " "),
	})
}
