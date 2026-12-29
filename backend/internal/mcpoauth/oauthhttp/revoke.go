package oauthhttp

import (
	"net/http"

	"github.com/google/uuid"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/mcpoauth"
)

// handleRevoke is RFC 7009 revocation. Any token, known or not, answers 200; revoking either
// token of a grant revokes the grant (ADR 0020 Decision 9). token_type_hint is ignored.
func (h *Handler) handleRevoke(w http.ResponseWriter, r *http.Request) {
	if h.d.Tokens == nil {
		h.notFound(w, r)
		return
	}
	form, ok := readForm(w, r)
	if !ok {
		return
	}
	token := form.Get("token")
	if token == "" {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "token is required")
		return
	}
	var client uuid.UUID // Nil = any client
	if v := form.Get("client_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil { // an unknown client holds no token: nothing to revoke
			w.WriteHeader(http.StatusOK)
			return
		}
		client = id
	}
	g, revoked, err := h.d.Tokens.RevokeByToken(r.Context(), token, client)
	if err != nil {
		if h.d.Logger != nil {
			h.d.Logger.Error("mcp oauth revoke failed", "err", err)
		}
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "revocation failed")
		return
	}
	if revoked {
		h.record(r, revokeEvent(g))
	}
	w.WriteHeader(http.StatusOK)
}

// revokeEvent is a grant revoked through its own token.
func revokeEvent(g mcpoauth.RevokedGrant) audit.Event {
	return audit.Event{
		ActorKind: audit.KindGrant,
		KeyID:     g.GrantID.String(),
		ActorID:   g.UserID.String(),
		Actor:     g.PersonName,
		Action:    EventRevoke,
		Target:    g.GrantID.String(),
		Detail:    map[string]any{"client": g.ClientName, "client_id": g.ClientID.String()},
	}
}
