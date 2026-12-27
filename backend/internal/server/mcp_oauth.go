package server

import (
	"context"
	"net/http"
	"net/url"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authzsubject"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/mcpoauth"
	"hatamoto.dev/core/internal/mcpoauth/oauthhttp"
	"hatamoto.dev/core/internal/siteconfig"
)

var (
	_ oauthhttp.Store      = (*mcpoauth.Store)(nil)
	_ oauthhttp.TokenStore = (*mcpoauth.Store)(nil)

	_ oauthhttp.AuthorizeStore = (*mcpoauth.Store)(nil)
	_ admin.MCPConsentStore    = (*mcpoauth.Store)(nil)
	_ admin.MCPGrantsStore     = (*mcpoauth.Store)(nil)
)

// mcpOAuthAllow refuses a person who may no longer let a client act for them
// (apikey.creator.act as the person, the check /mcp makes on every call).
func mcpOAuthAllow(ctx context.Context, p mcpoauth.Person) error {
	uid := p.UserID
	if !authzsubject.CreatorCanAct(ctx, &auth.APIKey{CreatedBy: &uid, CreatorRole: p.Role}) {
		return mcpoauth.ErrNotAllowed
	}
	return nil
}

// addMCPOAuthRetention makes the daily purge delete expired MCP sign-in rows, whatever the switch.
func (s *Server) addMCPOAuthRetention(w retentionAdder) {
	w.AddPurge("mcp sign-in", func(ctx context.Context) (int64, error) {
		if s.mcpOAuth == nil {
			return 0, nil
		}
		st, err := s.mcpOAuth.Purge(ctx)
		return st.Pending + st.Codes + st.AccessTokens + st.RefreshTokens + st.Grants + st.Clients, err
	})
}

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

// mcpSignInURL is the admin sign-in link the authorize page offers: next is the consent page for
// req. The admin address is read per request because it can change at runtime.
func (s *Server) mcpSignInURL(req string) string {
	p := s.adminPathValue()
	return p + "/login?next=" + url.QueryEscape(p+admin.ConsentPath+"?req="+req)
}

// mountMCPOAuth serves the MCP sign-in discovery documents, client
// registration, the authorization page, token issue and revocation (ADR 0020); all answer 404
// while the switch is off.
func (s *Server) mountMCPOAuth(r *httpx.Group) {
	d := oauthhttp.Deps{
		Origin:    publicOrigin(s.cfg),
		Enabled:   s.mcpOAuthEnabled,
		NotFound:  http.HandlerFunc(notFoundHandler),
		Logger:    s.logger,
		Allow:     mcpOAuthAllow,
		SignInURL: s.mcpSignInURL,
		Audit:     func(ctx context.Context, ev audit.Event) { s.recordProvisionerAudit(ctx, ev) },
	}
	if s.mcpOAuth != nil { // never a typed nil in the interface
		d.Store = s.mcpOAuth
		d.Tokens = s.mcpOAuth
		d.Authorize = s.mcpOAuth
	}
	h := oauthhttp.New(d)
	if s.mcpOAuth != nil {
		s.mcpOAuth.OnRevoke(h.ForgetGrants)
		s.mcpOAuth.OnReplace(h.EvictGrants)
	}
	h.Mount(r)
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
