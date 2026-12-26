package mcpoauth

import "strings"

// Paths of the protected resource and its RFC 9728 metadata (ADR 0020 Decisions 1 and 2).
const (
	ResourcePath         = "/mcp"
	ResourceMetadataPath = "/.well-known/oauth-protected-resource"
)

// Resource is the RFC 8707 audience of /mcp on the public origin: "<origin>/mcp".
// It is "" when origin is empty. Tokens and requests are compared against it.
func Resource(origin string) string {
	if o := trimOrigin(origin); o != "" {
		return o + ResourcePath
	}
	return ""
}

// ResourceMetadataURL is the value of resource_metadata on a 401 from /mcp; "" when origin is empty.
func ResourceMetadataURL(origin string) string {
	if o := trimOrigin(origin); o != "" {
		return o + ResourceMetadataPath
	}
	return ""
}

func trimOrigin(o string) string { return strings.TrimRight(strings.TrimSpace(o), "/") }
