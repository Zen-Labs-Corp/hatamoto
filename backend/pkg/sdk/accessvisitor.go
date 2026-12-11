package sdk

import (
	"fmt"
	"slices"
)

// PermAccessRead (SDK 0.32.0) lets a plugin read the current visitor's level
// and tiers through access.visitor.
const PermAccessRead Permission = "access.read"

// PermAccessIdentity (SDK 0.32.0) adds a per-plugin subject and the verified
// email to access.visitor, only when the access provider declares
// shares_identity. A warning permission; declare ^0.32.
const PermAccessIdentity Permission = "access.identity"

// FnAccessVisitor is access.visitor: {} -> AccessVisitorResult. Needs
// access.read.
const FnAccessVisitor = "access.visitor"

// Limits of access.visitor.
const (
	MaxVisitorTiers        = 32
	MaxVisitorSubjectBytes = 256
	MaxVisitorEmailBytes   = 254
)

// AccessVisitorValue is the value of the access.visitor filter (SDK 0.32) the
// access provider answers. In: Cookies (declared names only). Out: Level
// (public|members|paid), Tiers (held tier slugs), Subject and Email (only read
// from a provider that sets shares_identity).
type AccessVisitorValue struct {
	Cookies map[string]string `json:"cookies"`
	Level   string            `json:"level,omitempty"`
	Tiers   []string          `json:"tiers,omitempty"`
	Subject string            `json:"subject,omitempty"`
	Email   string            `json:"email,omitempty"`
}

// AccessVisitorResult is the result of access.visitor. Tiers is always a list.
type AccessVisitorResult struct {
	Level   string   `json:"level"`
	Tiers   []string `json:"tiers"`
	Subject string   `json:"subject,omitempty"`
	Email   string   `json:"email,omitempty"`
}

// validateAccessVisitor checks shares_identity (valid only with
// access_provider) and that a manifest using the SDK 0.32 access names does
// not admit SDK 0.31.0, which has none of them.
func (m Manifest) validateAccessVisitor() error {
	if m.SharesIdentity && !m.AccessProvider {
		return fmt.Errorf("sdk: plugin %q: shares_identity is valid only with access_provider", m.Name)
	}
	if ok, _ := Satisfies("0.31.0", m.SDK); !ok {
		return nil
	}
	if m.SharesIdentity {
		return fmt.Errorf("sdk: plugin %q: shares_identity needs SDK 0.32: declare \"sdk\": \"^0.32\"", m.Name)
	}
	for _, p := range []Permission{PermAccessRead, PermAccessIdentity} {
		if slices.Contains(m.Permissions, p) {
			return fmt.Errorf("sdk: plugin %q: permission %q needs SDK 0.32: declare \"sdk\": \"^0.32\"", m.Name, p)
		}
	}
	return nil
}
