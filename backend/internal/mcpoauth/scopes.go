package mcpoauth

import (
	"errors"
	"slices"

	"hatamoto.dev/core/internal/auth"
)

// ErrScope is returned for a scope outside the two presets.
var ErrScope = errors.New("mcpoauth: scope not allowed")

// PresetRead is the read-only preset offered on the consent screen.
var PresetRead = []auth.APIKeyScope{
	auth.ScopeReadEntities, auth.ScopeReadMedia, auth.ScopeReadSEO, auth.ScopeReadComments,
}

// PresetReadWrite is the read-and-write preset: PresetRead plus the content write scopes.
var PresetReadWrite = append(slices.Clone(PresetRead),
	auth.ScopeWriteEntities, auth.ScopeWriteMedia, auth.ScopeWriteMenus, auth.ScopeWriteRedirects,
	auth.ScopeWriteTerms, auth.ScopeWriteSEO, auth.ScopeWriteComments,
)

// AllowedScope reports whether s belongs to one of the presets.
func AllowedScope(s string) bool {
	return slices.Contains(PresetReadWrite, auth.APIKeyScope(s))
}

// validScopes requires a non-empty list of allowed, distinct scopes.
func validScopes(in []string) error {
	if len(in) == 0 {
		return ErrScope
	}
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		if !AllowedScope(s) || seen[s] {
			return ErrScope
		}
		seen[s] = true
	}
	return nil
}

// LiveScopes clamps a grant's scopes to the presets and to the person's live role:
// an owner-only scope counts only for an owner (APIKey.HasScope holds that rule).
// authz.Can still decides each call; this is the clamp of ADR 0020 Decision 5.
func LiveScopes(granted []string, role string) []auth.APIKeyScope {
	out := make([]auth.APIKeyScope, 0, len(granted))
	for _, g := range granted {
		sc := auth.APIKeyScope(g)
		holder := &auth.APIKey{Scopes: []auth.APIKeyScope{sc}, CreatorRole: role}
		if !AllowedScope(g) || !holder.HasScope(sc) {
			continue
		}
		out = append(out, sc)
	}
	return out
}
