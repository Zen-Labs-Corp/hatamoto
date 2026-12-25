// Package mcpoauth stores the OAuth side of MCP sign-in (ADR 0020): clients, pending
// authorization requests, codes, grants and tokens. Secrets are stored as SHA-256 only.
package mcpoauth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strings"
)

// Token prefixes. They let a bearer be routed to the right verifier without a lookup.
const (
	AccessPrefix  = "hmo_"
	RefreshPrefix = "hmr_"
)

// newSecret returns prefix plus 32 random bytes (256 bits) as unpadded base64url,
// together with the SHA-256 that is stored in place of the plain value.
func newSecret(prefix string) (plain string, hash []byte, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, err
	}
	plain = prefix + base64.RawURLEncoding.EncodeToString(buf)
	return plain, hashSecret(plain), nil
}

// hashSecret returns the SHA-256 of a secret. The database holds only this value.
func hashSecret(plain string) []byte {
	sum := sha256.Sum256([]byte(plain))
	return sum[:]
}

// IsGrantToken reports whether a bearer looks like an access token issued by this package.
func IsGrantToken(bearer string) bool {
	return strings.HasPrefix(bearer, AccessPrefix)
}

// VerifyPKCE checks an RFC 7636 S256 code verifier against the stored challenge.
// The verifier must be 43..128 characters of [A-Za-z0-9-._~].
func VerifyPKCE(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	for i := 0; i < len(verifier); i++ {
		c := verifier[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '-' || c == '.' || c == '_' || c == '~':
		default:
			return false
		}
	}
	sum := sha256.Sum256([]byte(verifier))
	want := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(want), []byte(challenge)) == 1
}
