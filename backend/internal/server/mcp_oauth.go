package server

import (
	"context"
	"net/http"

	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/mcpoauth"
	"hatamoto.dev/core/internal/mcpoauth/oauthhttp"
	"hatamoto.dev/core/internal/siteconfig"
)

var _ oauthhttp.Store = (*mcpoauth.Store)(nil)

// mcpOAuthEnabled reads the owner switch "Let people connect MCP clients by
// signing in" (Settings > Integrations > Connected apps) from the cached site
// settings. Any error is off.
func (s *Server) mcpOAuthEnabled(ctx context.Context) bool {
	if s.mcpOAuthOn != nil {
		return s.mcpOAuthOn(ctx)
	}
	if s.siteConfig == nil {
		return false
	}
	c, err := s.siteConfig.Get(ctx)
	return err == nil && c.MCPOAuth
}

// mountMCPOAuth serves the MCP sign-in discovery documents and client
// registration (ADR 0020); all answer 404 while the switch is off.
func (s *Server) mountMCPOAuth(r *httpx.Group) {
	d := oauthhttp.Deps{
		Origin:   publicOrigin(s.cfg),
		Enabled:  s.mcpOAuthEnabled,
		NotFound: http.HandlerFunc(notFoundHandler),
		Logger:   s.logger,
	}
	if s.mcpOAuth != nil { // never a typed nil in the interface
		d.Store = s.mcpOAuth
	}
	oauthhttp.New(d).Mount(r)
}

// mcpSignInAdmin is the admin's view of the switch.
type mcpSignInAdmin struct{ site *siteconfig.Store }

func (a mcpSignInAdmin) Enabled(ctx context.Context) bool {
	c, err := a.site.Get(ctx)
	return err == nil && c.MCPOAuth
}

func (a mcpSignInAdmin) SetEnabled(ctx context.Context, on bool) error {
	return a.site.SetMCPOAuth(ctx, on)
}
