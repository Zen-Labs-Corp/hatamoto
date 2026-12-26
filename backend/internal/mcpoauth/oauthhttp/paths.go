package oauthhttp

// Paths of the OAuth endpoints (ADR 0020). The protected-resource metadata paths live in
// mcpoauth (ResourceMetadataPath).
const (
	AuthServerMetadataPath = "/.well-known/oauth-authorization-server"
	AuthorizePath          = "/oauth/authorize"
	TokenPath              = "/oauth/token"
	RegisterPath           = "/oauth/register"
	RevokePath             = "/oauth/revoke"
)
