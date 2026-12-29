package oauthhttp

import (
	"net/http"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/mcpoauth"
)

// resourceMetadata is the RFC 9728 document of /mcp.
type resourceMetadata struct {
	Resource               string   `json:"resource"`
	AuthorizationServers   []string `json:"authorization_servers"`
	ScopesSupported        []string `json:"scopes_supported"`
	BearerMethodsSupported []string `json:"bearer_methods_supported"`
}

// serverMetadata is the RFC 8414 document of the authorization server.
type serverMetadata struct {
	Issuer                                     string   `json:"issuer"`
	AuthorizationEndpoint                      string   `json:"authorization_endpoint"`
	TokenEndpoint                              string   `json:"token_endpoint"`
	RegistrationEndpoint                       string   `json:"registration_endpoint"`
	RevocationEndpoint                         string   `json:"revocation_endpoint"`
	ResponseTypesSupported                     []string `json:"response_types_supported"`
	GrantTypesSupported                        []string `json:"grant_types_supported"`
	CodeChallengeMethodsSupported              []string `json:"code_challenge_methods_supported"`
	TokenEndpointAuthMethodsSupported          []string `json:"token_endpoint_auth_methods_supported"`
	RevocationEndpointAuthMethodsSupported     []string `json:"revocation_endpoint_auth_methods_supported"`
	ScopesSupported                            []string `json:"scopes_supported"`
	AuthorizationResponseIssParameterSupported bool     `json:"authorization_response_iss_parameter_supported"`
}

func (h *Handler) origin() string { return strings.TrimRight(h.d.Origin, "/") }

// scopesSupported lists the read-and-write preset, in its order.
func scopesSupported() []string {
	out := make([]string, len(mcpoauth.PresetReadWrite))
	for i, s := range mcpoauth.PresetReadWrite {
		out[i] = string(s)
	}
	return out
}

func (h *Handler) handleResourceMetadata(w http.ResponseWriter, _ *http.Request) {
	o := h.origin()
	jsonx.WriteJSON(w, http.StatusOK, resourceMetadata{
		Resource:               mcpoauth.Resource(o),
		AuthorizationServers:   []string{o},
		ScopesSupported:        scopesSupported(),
		BearerMethodsSupported: []string{"header"},
	})
}

func (h *Handler) handleServerMetadata(w http.ResponseWriter, _ *http.Request) {
	o := h.origin()
	jsonx.WriteJSON(w, http.StatusOK, serverMetadata{
		Issuer:                                     o,
		AuthorizationEndpoint:                      o + AuthorizePath,
		TokenEndpoint:                              o + TokenPath,
		RegistrationEndpoint:                       o + RegisterPath,
		RevocationEndpoint:                         o + RevokePath,
		ResponseTypesSupported:                     []string{"code"},
		GrantTypesSupported:                        []string{"authorization_code", "refresh_token"},
		CodeChallengeMethodsSupported:              []string{"S256"},
		TokenEndpointAuthMethodsSupported:          []string{"none"},
		RevocationEndpointAuthMethodsSupported:     []string{"none"},
		ScopesSupported:                            scopesSupported(),
		AuthorizationResponseIssParameterSupported: true,
	})
}
