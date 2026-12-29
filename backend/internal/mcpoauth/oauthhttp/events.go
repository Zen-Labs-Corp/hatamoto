package oauthhttp

import (
	"net/http"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/mcpoauth"
	"hatamoto.dev/core/internal/middleware"
)

// Admin audit actions written by the token and revocation endpoints.
const (
	EventConnect      = "mcp_oauth.connect"
	EventRevoke       = "mcp_oauth.revoke"
	EventRefreshReuse = "mcp_oauth.refresh_reuse"
)

// record writes ev with the caller's address and user agent; a nil Audit drops it.
func (h *Handler) record(r *http.Request, ev audit.Event) {
	if h.d.Audit == nil {
		return
	}
	ev.IP = middleware.GetClientIP(r)
	ev.UserAgent = r.UserAgent()
	h.d.Audit(r.Context(), ev)
}

// connectEvent is a person connecting a client. The detail holds no token or code.
func connectEvent(p mcpoauth.Pair, c mcpoauth.Client) audit.Event {
	return audit.Event{
		ActorKind: audit.KindGrant,
		KeyID:     p.GrantID.String(),
		ActorID:   p.Person.UserID.String(),
		Actor:     p.Person.Name,
		Action:    EventConnect,
		Target:    p.GrantID.String(),
		Detail:    map[string]any{"client": c.Name, "client_id": c.ID.String(), "scopes": p.Scopes},
	}
}

// reuseEvent is a refresh token replayed after the grace window: the grant was revoked.
func reuseEvent(re *mcpoauth.RefreshError) audit.Event {
	return audit.Event{
		ActorKind: audit.KindSystem,
		Actor:     "system",
		Action:    EventRefreshReuse,
		Target:    re.GrantID.String(),
		Detail:    map[string]any{"person_id": re.UserID.String()},
	}
}
