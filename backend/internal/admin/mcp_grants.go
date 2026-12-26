package admin

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/mcpoauth"
)

// MCPGrantsStore is the part of mcpoauth.Store the Connected apps lists use.
type MCPGrantsStore interface {
	ListForUser(ctx context.Context, userID uuid.UUID) ([]mcpoauth.GrantView, error)
	ListAll(ctx context.Context) ([]mcpoauth.GrantView, error)
	RevokeOwn(ctx context.Context, userID, grantID uuid.UUID) error
	RevokeAny(ctx context.Context, grantID, by uuid.UUID) error
}

// AuditMCPDisconnect is a connection disconnected from the admin (same action as /oauth/revoke).
const AuditMCPDisconnect = "mcp_oauth.revoke"

// grantAccessLabel names a grant's preset: any write scope means "Read and edit".
func grantAccessLabel(scopes []string) string {
	for _, s := range scopes {
		if strings.HasPrefix(s, "write:") {
			return "Read and edit"
		}
	}
	return "Read only"
}

// grantLastUsed words when a grant was last used: "Never" when it was not.
func grantLastUsed(now time.Time, t *time.Time) string {
	if t == nil {
		return "Never"
	}
	return relTime(now, *t)
}

// connectedAppDisconnect is the person route suffix after /profile.
const connectedAppDisconnect = "/connected-apps/{id}/disconnect"

// handleConnectedAppDisconnectOwn disconnects one of the signed-in person's own connections.
// An unknown, already revoked or foreign id gets the same answer, so nothing leaks.
func (a *Admin) handleConnectedAppDisconnectOwn(w http.ResponseWriter, r *http.Request) {
	st := a.deps.MCPGrants
	if st == nil {
		a.Error(w, r, http.StatusNotFound, "Page not found", "That address does not exist in the admin.")
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	cu := userFrom(r.Context())
	if err != nil || cu == nil {
		a.Error(w, r, http.StatusNotFound, "Page not found", "That address does not exist in the admin.")
		return
	}
	uid, ok := sessionUserID(cu)
	if !ok {
		a.Error(w, r, http.StatusNotFound, "Page not found", "That address does not exist in the admin.")
		return
	}
	a.disconnectDone(w, r, st.RevokeOwn(r.Context(), uid, id), id, "self", a.adminPath+"/profile#connected-apps",
		"Disconnected. The app can no longer act as you.")
}

// handleConnectedAppDisconnectAny disconnects any person's connection (owner group).
func (a *Admin) handleConnectedAppDisconnectAny(w http.ResponseWriter, r *http.Request) {
	st := a.deps.MCPGrants
	if st == nil {
		a.unavailable(w, r, "Connected apps")
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		a.Error(w, r, http.StatusNotFound, "Page not found", "That address does not exist in the admin.")
		return
	}
	cu := userFrom(r.Context())
	if cu == nil {
		a.Error(w, r, http.StatusForbidden, "Not allowed", "You are not allowed to do that.")
		return
	}
	uid, ok := sessionUserID(cu)
	if !ok {
		a.Error(w, r, http.StatusForbidden, "Not allowed", "You are not allowed to do that.")
		return
	}
	a.disconnectDone(w, r, st.RevokeAny(r.Context(), id, uid), id, "owner", a.adminPath+connectedAppsPath,
		"Disconnected. The app can no longer act as that person.")
}

// disconnectDone answers a Disconnect: a missing grant is not an error, a store failure is.
func (a *Admin) disconnectDone(w http.ResponseWriter, r *http.Request, err error, id uuid.UUID, by, back, okMsg string) {
	switch {
	case errors.Is(err, mcpoauth.ErrNotFound):
		a.SetFlash(w, r, "info", "That app was already disconnected.")
	case err != nil:
		a.logger().Error("mcp connection disconnect", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "That app could not be disconnected. Try again in a moment.")
		return
	default:
		a.audit(r, AuditMCPDisconnect, id.String(), map[string]any{"by": by})
		a.SetFlash(w, r, "success", okMsg)
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}
