package config

import "testing"

// PUBLIC_API_PREFIX under /oauth booted before /oauth existed and must keep booting.
func TestPublicAPIPrefixUnderOAuthAllowed(t *testing.T) {
	if err := ValidatePublicAPIPrefix("/oauth/v1"); err != nil {
		t.Errorf("/oauth/v1 refused: %v", err)
	}
}
