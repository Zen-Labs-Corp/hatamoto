package admin

import (
	"context"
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
