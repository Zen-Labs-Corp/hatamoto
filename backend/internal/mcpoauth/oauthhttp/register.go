package oauthhttp

import (
	"errors"
	"mime"
	"net/http"
	"slices"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/mcpoauth"
)

const maxRegisterBody = 16 << 10

// RegisterRate and RegisterBurst limit registration per client IP (IPv6 by /64):
// a burst of 10, then one a minute (ADR 0020 Decision 3; the eviction flood).
const (
	RegisterRate  = 1.0 / 60
	RegisterBurst = 10
)

const maxRedirectURIs = 10

// registerRequest is the RFC 7591 request; unknown members are ignored.
type registerRequest struct {
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
}

type registerResponse struct {
	ClientID                string   `json:"client_id"`
	ClientIDIssuedAt        int64    `json:"client_id_issued_at"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

var (
	supportedGrantTypes    = []string{"authorization_code", "refresh_token"}
	supportedResponseTypes = []string{"code"}
)

// subsetOrDefault returns in (deduplicated) when every entry is in allowed, allowed itself
// when in is empty, and false otherwise.
func subsetOrDefault(in, allowed []string) ([]string, bool) {
	if len(in) == 0 {
		return slices.Clone(allowed), true
	}
	var out []string
	for _, v := range in {
		if !slices.Contains(allowed, v) {
			return nil, false
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out, true
}

// handleRegister is RFC 7591 registration of a public client. Descriptions are fixed
// strings: no client value is echoed or logged.
func (h *Handler) handleRegister(w http.ResponseWriter, r *http.Request) {
	if h.d.Store == nil {
		h.notFound(w, r)
		return
	}
	const meta = "invalid_client_metadata"
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeOAuthError(w, http.StatusBadRequest, meta, "content type must be application/json")
		return
	}
	var req registerRequest
	if status, _ := jsonx.DecodeRequest(w, r, &req, maxRegisterBody); status != 0 {
		writeOAuthError(w, http.StatusBadRequest, meta, "request body is not valid JSON")
		return
	}
	if req.TokenEndpointAuthMethod != "" && req.TokenEndpointAuthMethod != "none" {
		writeOAuthError(w, http.StatusBadRequest, meta, "only public clients are supported")
		return
	}
	grants, ok := subsetOrDefault(req.GrantTypes, supportedGrantTypes)
	if !ok {
		writeOAuthError(w, http.StatusBadRequest, meta, "unsupported grant type")
		return
	}
	responses, ok := subsetOrDefault(req.ResponseTypes, supportedResponseTypes)
	if !ok {
		writeOAuthError(w, http.StatusBadRequest, meta, "unsupported response type")
		return
	}
	var uris []string
	for _, u := range req.RedirectURIs {
		if !slices.Contains(uris, u) {
			uris = append(uris, u)
		}
	}
	if len(uris) < 1 || len(uris) > maxRedirectURIs {
		writeOAuthError(w, http.StatusBadRequest, meta, "between 1 and 10 redirect URIs are required")
		return
	}
	for _, u := range uris {
		if mcpoauth.ValidRedirectURI(u) != nil {
			writeOAuthError(w, http.StatusBadRequest, "invalid_redirect_uri", "a redirect URI is not allowed")
			return
		}
	}
	c, err := h.d.Store.RegisterClient(r.Context(), mcpoauth.CleanClientName(req.ClientName), uris)
	switch {
	case errors.Is(err, mcpoauth.ErrClientCap):
		writeOAuthError(w, http.StatusServiceUnavailable, "temporarily_unavailable", "too many clients are registered; try again later")
		return
	case errors.Is(err, mcpoauth.ErrInvalidInput):
		writeOAuthError(w, http.StatusBadRequest, meta, "client metadata is not acceptable")
		return
	case err != nil:
		if h.d.Logger != nil {
			h.d.Logger.Error("mcp oauth register failed", "err", err)
		}
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "registration failed")
		return
	}
	jsonx.WriteJSON(w, http.StatusCreated, registerResponse{
		ClientID: c.ID.String(), ClientIDIssuedAt: c.CreatedAt.Unix(), ClientName: c.Name,
		RedirectURIs: c.RedirectURIs, GrantTypes: grants, ResponseTypes: responses, TokenEndpointAuthMethod: "none",
	})
}
