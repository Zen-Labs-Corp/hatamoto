package mcpserver

import (
	"context"
	"encoding/json/jsontext"
	"strings"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	hmauth "hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/mcpoauth"
)

// grantKeyName is the name a grant's in-memory key carries into version summaries
// ("[mcp:<name>]", tools_versions.go, tools_content.go, tools_builder_docs.go). The client
// chose it, so it is cleaned, brackets become parentheses, and it is capped at 40 runes.
func grantKeyName(client string) string {
	n := strings.NewReplacer("[", "(", "]", ")").Replace(mcpoauth.CleanClientName(client))
	if r := []rune(n); len(r) > 40 {
		n = strings.TrimSpace(string(r[:40]))
	}
	return n
}

// grantCaller is the person and client behind a grant token; nil for an API key.
type grantCaller struct {
	ID, ClientID           uuid.UUID
	ClientName, PersonName string
}

type grantCtxKey struct{}

// withGrant puts g in ctx; a nil g leaves ctx unchanged.
func withGrant(ctx context.Context, g *grantCaller) context.Context {
	if g == nil {
		return ctx
	}
	return context.WithValue(ctx, grantCtxKey{}, g)
}

// grantFrom returns the grant behind ctx, or nil for an API key.
func grantFrom(ctx context.Context) *grantCaller {
	g, _ := ctx.Value(grantCtxKey{}).(*grantCaller)
	return g
}

// grantOf returns the grant the bearer verified as, or nil for an API key.
func grantOf(req *mcp.CallToolRequest) *grantCaller {
	if req.Extra != nil && req.Extra.TokenInfo != nil {
		if g, ok := req.Extra.TokenInfo.Extra["grant"].(*grantCaller); ok {
			return g
		}
	}
	return nil
}

// grantScopes clamps a grant's scopes to the presets and to the live role: owner-only scopes
// only for an owner. authz.Can still decides each call; this is the clamp ADR 0020 rule 5 asks for.
func grantScopes(granted []string, role string) []hmauth.APIKeyScope {
	out := make([]hmauth.APIKeyScope, 0, len(granted))
	for _, g := range granted {
		sc := hmauth.APIKeyScope(g)
		// HasScope holds the owner-only rule: such a scope counts only for an owner role.
		holder := &hmauth.APIKey{Scopes: []hmauth.APIKeyScope{sc}, CreatorRole: role}
		if !mcpoauth.AllowedScope(g) || !holder.HasScope(sc) {
			continue
		}
		out = append(out, sc)
	}
	return out
}

// record writes the call's audit row: for a grant api_key_id stays empty, grant_id is set and
// the name is the person's (ADR 0020 Decision 8).
func (s *Server) record(ctx context.Context, key *hmauth.APIKey, tool string, args jsontext.Value, err error) {
	e := AuditEntry{KeyID: key.ID, KeyName: key.Name, Tool: tool, Args: args, Err: err}
	if g := grantFrom(ctx); g != nil {
		e.KeyID, e.GrantID, e.KeyName = uuid.Nil, g.ID, g.PersonName
	}
	s.d.Audit.Record(ctx, e)
}
