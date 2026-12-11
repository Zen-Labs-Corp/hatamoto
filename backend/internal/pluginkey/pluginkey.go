// Package pluginkey derives the per-plugin pseudonymous commenter key handed
// to plugins that hold comments.read (PLUGIN_API.md "Visitor and commenter
// keys"): HMAC-SHA256 under DeriveKey(secret, "plugin-client/commenter") over
// "<plugin>:<commenter id>", base64url without padding. It derives the
// per-plugin access.visitor subject the same way under its own key,
// DeriveKey(secret, "plugin-client/access-subject"), over
// "<provider>:<plugin>:<provider subject>". It also carries the
// commenter id through a context (commenter.go); the id never enters an sdk
// value. Keys are never stored; rotating the server secret changes them.
package pluginkey

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/secretbox"
)

// Deriver holds the commenter derivation key. A nil *Deriver derives nothing.
type Deriver struct{ commenter, subject []byte }

// New returns nil for an empty secret: no secret, no keys.
func New(serverSecret string) *Deriver {
	if serverSecret == "" {
		return nil
	}
	return &Deriver{
		commenter: secretbox.DeriveKey(serverSecret, "plugin-client/commenter"),
		subject:   secretbox.DeriveKey(serverSecret, "plugin-client/access-subject"),
	}
}

// Commenter returns the plugin's key for the commenter, or "" for a nil
// Deriver, an empty plugin or uuid.Nil.
func (d *Deriver) Commenter(plugin string, id uuid.UUID) string {
	if d == nil || plugin == "" || id == uuid.Nil {
		return ""
	}
	m := hmac.New(sha256.New, d.commenter)
	m.Write([]byte(plugin + ":" + id.String()))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// AccessSubject returns the plugin's access.visitor subject for the provider's
// subject: HMAC-SHA256 over "<provider>:<plugin>:<subject>", base64url without
// padding. Plugin names hold no ':', so the encoding is unambiguous. It is ""
// for a nil Deriver or any empty input.
func (d *Deriver) AccessSubject(provider, plugin, subject string) string {
	if d == nil || provider == "" || plugin == "" || subject == "" {
		return ""
	}
	m := hmac.New(sha256.New, d.subject)
	m.Write([]byte(provider + ":" + plugin + ":" + subject))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
